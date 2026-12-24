package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/mraj602/watchyard/internal/codexcli"
	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/version"
)

const codexUsage = `usage: wy codex run [--account K] [--dir D] [--model M] [--effort E]
                    [--sandbox read-only|workspace-write|danger-full-access] [--yolo]
                    [--skip-git-repo-check] [--resume ID] [--timeout 30m] [--task-kind K]
                    [--source lane|bench] [--job-ref R] [--bench-task T] [--json] <prompt | ->

Runs OpenAI's Codex CLI headlessly (codex exec --json, the prompt on its stdin), prints its
last message and records the job (tokens, the 5-hour plan quota it used, how long it took)
in <state>/jobs. "-" reads the prompt from stdin. The run is read-only unless you say
otherwise, a resumed one too, and codex requires a git repository. --sandbox
workspace-write lets it edit, --yolo drops the sandbox and approvals (--dangerously-bypass-approvals-and-sandbox). See
docs/providers.md, Codex.

       wy codex account add <key> [--home DIR]   a further account (its own CODEX_HOME);
                                                 prints the login command for you to run
       wy codex account list

--account picks one of the accounts in [providers.codex.accounts.<key>] (default: the
default account, ~/.codex or CODEX_HOME).
`

func runCodex(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(stderr, codexUsage)
		return errUsage
	}
	switch args[0] {
	case "run":
		return runCodexRun(args[1:], stdout, stderr)
	case "account":
		return runProviderAccount("codex", args[1:], stdout, stderr)
	case "-h", "--help", "help":
		fmt.Fprint(stdout, codexUsage)
		return nil
	}
	fmt.Fprintf(stderr, "wy codex: unknown subcommand %q\n%s", args[0], codexUsage)
	return errUsage
}

type codexRunOptions struct {
	model, effort, sandbox, resume string
	yolo, skipGit                  bool
}

// codexRunArgs is the argument list of one headless codex run. The prompt is read from
// stdin ("-"). --sandbox belongs to exec and goes before `resume`.
//
// Without --sandbox or --yolo the run is pinned to read-only: left to itself codex takes
// config.toml's sandbox_mode, else workspace-write in a project it has a trust decision for,
// and a resumed thread keeps the sandbox it was saved with.
func codexRunArgs(o codexRunOptions) []string {
	a := []string{"exec"}
	if o.sandbox == "" && !o.yolo {
		o.sandbox = "read-only"
	}
	if o.sandbox != "" {
		a = append(a, "--sandbox", o.sandbox)
	}
	if o.resume != "" {
		a = append(a, "resume")
	}
	a = append(a, "--json")
	if o.model != "" {
		a = append(a, "--model", o.model)
	}
	if o.effort != "" {
		a = append(a, "--effort", o.effort)
	}
	if o.skipGit {
		a = append(a, "--skip-git-repo-check")
	}
	if o.yolo {
		a = append(a, "--dangerously-bypass-approvals-and-sandbox")
	}
	if o.resume != "" {
		a = append(a, o.resume)
	}
	return append(a, "-")
}

// codexFiveHour is the 5-hour window of a login, if codex reports one.
func codexFiveHour(i codexcli.Info) (codexcli.Window, bool) {
	if i.Limits != nil {
		for _, w := range []*codexcli.Window{i.Limits.Primary, i.Limits.Secondary} {
			if w != nil && w.WindowDurationMins != nil && *w.WindowDurationMins == 300 {
				return *w, true
			}
		}
	}
	return codexcli.Window{}, false
}

func runCodexRun(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("codex run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var dir, account string
	var x codexRunOptions
	var asJSON bool
	var timeout time.Duration
	o := jobs.Outcome{Provider: "codex", Account: "default"}
	fs.StringVar(&account, "account", "", "codex account key (default: the default account)")
	fs.StringVar(&dir, "dir", "", "working directory")
	fs.StringVar(&x.model, "model", "", "model (default: codex's own config)")
	fs.StringVar(&x.effort, "effort", "", "reasoning effort (needs a codex that has --effort)")
	fs.StringVar(&x.sandbox, "sandbox", "", "read-only (the default), workspace-write or danger-full-access")
	fs.BoolVar(&x.yolo, "yolo", false, "no sandbox, no approvals (--dangerously-bypass-approvals-and-sandbox)")
	fs.BoolVar(&x.skipGit, "skip-git-repo-check", false, "run outside a git repository")
	fs.StringVar(&x.resume, "resume", "", "continue a codex thread id")
	fs.DurationVar(&timeout, "timeout", 0, "overall timeout")
	fs.BoolVar(&asJSON, "json", false, "print the response, the run's facts and the job record as JSON")
	fs.StringVar(&o.TaskKind, "task-kind", "", "task kind (tasks.kinds)")
	fs.StringVar(&o.Source, "source", jobs.SourceLane, "lane or bench")
	fs.StringVar(&o.JobRef, "job-ref", "", "the job's reference (default: the codex thread id)")
	fs.StringVar(&o.BenchTask, "bench-task", "", "bench task id")
	if err := fs.Parse(args); err != nil {
		return usageErr(err)
	}
	if fs.NArg() < 1 {
		fmt.Fprint(stderr, codexUsage)
		return errUsage
	}
	switch x.sandbox {
	case "", "read-only", "workspace-write", "danger-full-access":
	default:
		return badArg(fmt.Errorf("--sandbox: want read-only, workspace-write or danger-full-access, not %q", x.sandbox))
	}
	if strings.HasPrefix(x.resume, "-") {
		return badArg(fmt.Errorf("--resume: %q is not a thread id", x.resume))
	}
	prompt := strings.Join(fs.Args(), " ")
	if prompt == "-" {
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 4<<20))
		if err != nil {
			return err
		}
		prompt = string(b)
	}
	env, err := openJobEnv()
	if err != nil {
		return err
	}
	if err := env.checkTaskKind(o.TaskKind); err != nil {
		return badArg(err)
	}
	if o.Source != jobs.SourceLane && o.Source != jobs.SourceBench {
		return badArg(fmt.Errorf("--source: want lane or bench, not %q", o.Source))
	}
	pc := env.cfg.Provider("codex")
	if !pc.Enabled {
		return &exitError{code: 3, err: errors.New("codex is turned off ([providers.codex] enabled = false)")}
	}
	ac, err := pickProviderAccount(env.cfg, "codex", account)
	if err != nil {
		return badArg(err)
	}
	o.Account, o.Model, o.Effort = ac.Key, x.model, x.effort
	cenv := codexAccountEnv(ac)
	bin := pc.Bin
	if bin == "" {
		if bin, err = codexLocate(grokHome()); err != nil {
			return &exitError{code: 3, err: err}
		}
	}
	ctx := context.Background()
	cli := &codexcli.Client{Bin: bin, TTL: -1, Env: cenv, ClientVersion: version.Version}
	before, berr := cli.Info(ctx)

	rctx := ctx
	if timeout > 0 {
		var cancel context.CancelFunc
		rctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	var out bytes.Buffer
	cmd := exec.CommandContext(rctx, bin, codexRunArgs(x)...)
	cmd.Dir = dir
	cmd.Env = cenv
	cmd.Stdin = strings.NewReader(prompt)
	cmd.Stdout = &out
	cmd.Stderr = stderr
	// SIGTERM first: an npm install of codex is a node launcher that may run the real binary
	// as its child, and a kill would end the launcher and leave codex working. SIGTERM is
	// passed on. WaitDelay kills what has not ended.
	cmd.Cancel = func() error {
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			return cmd.Process.Kill() // Windows has no SIGTERM
		}
		return nil
	}
	cmd.WaitDelay = 5 * time.Second
	start := time.Now()
	runErr := cmd.Run()
	wall := time.Since(start)
	if rctx.Err() != nil {
		return &exitError{code: 1, err: fmt.Errorf("codex run: timed out after %s", timeout)}
	}
	var ee *exec.ExitError
	if runErr != nil && !errors.As(runErr, &ee) {
		return &exitError{code: 1, err: fmt.Errorf("codex run: %w", runErr)}
	}
	run, perr := codexcli.ParseExec(&out)
	if perr != nil {
		if runErr != nil {
			return &exitError{code: 1, err: fmt.Errorf("codex run: %w", runErr)}
		}
		return &exitError{code: 1, err: fmt.Errorf("codex run: %w", perr)}
	}

	o.StartedAt = start.UTC()
	o.DurationMS = wall.Milliseconds()
	// A resumed thread's first usage report counts from zero in the new process, so it can
	// include turns already recorded: the tokens of a resumed run are left unknown.
	if x.resume == "" {
		u := run.Usage
		// codex counts cached input inside input_tokens; the store keeps them apart.
		o.TokensIn = max(0, u.InputTokens-u.CachedInputTokens)
		o.TokensCached, o.TokensOut, o.TokensThinking = max(0, u.CachedInputTokens), max(0, u.OutputTokens), max(0, u.ReasoningTokens)
	}
	if o.JobRef == "" {
		o.JobRef = run.ThreadID
	}
	// The quota used is the 5-hour window's change over the run: an estimate (other work on
	// the same account counts too); a reset in between leaves it unknown.
	if b, ok := codexFiveHour(before); berr == nil && ok {
		if after, aerr := cli.Info(ctx); aerr == nil {
			a, ok := codexFiveHour(after)
			same := ok && (a.ResetsAt == nil) == (b.ResetsAt == nil) &&
				(a.ResetsAt == nil || math.Abs(float64(*a.ResetsAt-*b.ResetsAt)) < 60)
			if d := math.Round((a.UsedPercent-b.UsedPercent)*1e4) / 1e4; same && d >= 0 {
				o.QuotaPct, o.QuotaEst = &d, true
			}
		}
	}
	rec, recErr := recordProviderRun(env, o)
	if recErr != nil {
		fmt.Fprintf(stderr, "wy codex: job not recorded: %v\n", recErr)
	}
	if asJSON {
		v := struct {
			Response string             `json:"response"`
			Run      codexcli.RunResult `json:"run"`
			Job      *jobs.Outcome      `json:"job"`
		}{Response: run.Response, Run: run}
		if recErr == nil {
			v.Job = &rec
		}
		if err := json.NewEncoder(stdout).Encode(v); err != nil {
			return err
		}
	} else {
		if run.Response != "" {
			fmt.Fprintln(stdout, strings.TrimRight(run.Response, "\n"))
		}
		tokens := "tokens unknown for a resumed thread"
		if x.resume == "" {
			tokens = fmt.Sprintf("%d tokens", run.Usage.InputTokens+run.Usage.OutputTokens)
		}
		quota := "quota unknown"
		if o.QuotaPct != nil {
			quota = fmt.Sprintf("about %.0f%% of the 5-hour quota", *o.QuotaPct)
		}
		fmt.Fprintf(stderr, "codex thread %s (%d turns, %s, %s)\n", jobDash(run.ThreadID), run.Turns, tokens, quota)
		if recErr == nil {
			fmt.Fprintf(stderr, "wy job %s\n", rec.RecordID)
		}
	}
	switch {
	case run.Failed || runErr != nil:
		msg := run.Error
		if msg == "" && runErr != nil {
			msg = runErr.Error()
		}
		return &exitError{code: 1, err: fmt.Errorf("codex run: %s", firstNonEmpty(msg, "turn failed"))}
	case run.Turns == 0:
		return &exitError{code: 1, err: errors.New("codex run: no turn completed")}
	}
	return nil
}
