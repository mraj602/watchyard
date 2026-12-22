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
	"time"

	"github.com/mraj602/watchyard/internal/agycli"
	"github.com/mraj602/watchyard/internal/jobs"
	agyprov "github.com/mraj602/watchyard/internal/provider/agy"
)

const agyUsage = `usage: wy agy run [--account K] [--dir D] [--model M] [--effort E] [--yolo] [--resume ID]
                  [--timeout 30m] [--task-kind K] [--source lane|bench] [--job-ref R]
                  [--bench-task T] [--json] <prompt | ->

Runs Google's Antigravity CLI headlessly (agy -p <prompt> --output-format json), prints its
answer and records the job (tokens, the 5-hour plan quota it used, how long it took) in
<state>/jobs. "-" reads the prompt from stdin. With [providers.agy] remote_control = true
(the default) agy is started with --remote-control, so the run can be followed in a browser;
set it to false to run without. See docs/providers.md, Jobs.

       wy agy account add <key> [--home DIR]   a further agy account (its own HOME); prints the
                                               login command for you to run
       wy agy account list
       wy agy rc status|stop [--account K]     agy's remote-control daemon for that account

--account picks one of the accounts in [providers.agy.accounts.<key>] (default: the default
account, this user's own HOME).
`

func runAgy(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(stderr, agyUsage)
		return errUsage
	}
	switch args[0] {
	case "run":
		return runAgyRun(args[1:], stdout, stderr)
	case "account":
		return runProviderAccount("agy", args[1:], stdout, stderr)
	case "rc":
		return runAgyRC(args[1:], stdout, stderr)
	case "-h", "--help", "help":
		fmt.Fprint(stdout, agyUsage)
		return nil
	}
	fmt.Fprintf(stderr, "wy agy: unknown subcommand %q\n%s", args[0], agyUsage)
	return errUsage
}

// agyRunArgs is the argument list of one headless agy run.
func agyRunArgs(prompt, model, effort, resume string, yolo, remote bool) []string {
	a := []string{"-p", prompt, "--output-format", "json"}
	if model != "" {
		a = append(a, "--model", model)
	}
	if effort != "" {
		a = append(a, "--effort", effort)
	}
	if resume != "" {
		a = append(a, "--conversation", resume)
	}
	if yolo {
		a = append(a, "--dangerously-skip-permissions")
	}
	if remote {
		a = append(a, "--remote-control")
	}
	return a
}

// agyFiveHourUsed is the used percentage of the 5-hour bucket of a quota group.
func agyFiveHourUsed(u agycli.Usage, group string) (float64, bool) {
	for _, g := range u.Groups {
		if g.Name != group {
			continue
		}
		for _, b := range g.Buckets {
			if b.Window == "5h" {
				return agycli.UsedPct(b.RemainingFraction), true
			}
		}
	}
	return 0, false
}

func runAgyRun(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("agy run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var dir, model, effort, resume, account string
	var yolo, asJSON bool
	var timeout time.Duration
	o := jobs.Outcome{Provider: "agy", Account: "default"}
	fs.StringVar(&account, "account", "", "agy account key (default: the default account)")
	fs.StringVar(&dir, "dir", "", "working directory")
	fs.StringVar(&model, "model", "", "model id (default: agy's current model)")
	fs.StringVar(&effort, "effort", "", "reasoning effort (low, medium, high, xhigh, max)")
	fs.BoolVar(&yolo, "yolo", false, "auto-approve all tool calls (--dangerously-skip-permissions)")
	fs.StringVar(&resume, "resume", "", "continue an agy conversation id")
	fs.DurationVar(&timeout, "timeout", 0, "overall timeout")
	fs.BoolVar(&asJSON, "json", false, "print the response, agy's run JSON and the job record as JSON")
	fs.StringVar(&o.TaskKind, "task-kind", "", "task kind (tasks.kinds)")
	fs.StringVar(&o.Source, "source", jobs.SourceLane, "lane or bench")
	fs.StringVar(&o.JobRef, "job-ref", "", "the job's reference (default: the agy conversation id)")
	fs.StringVar(&o.BenchTask, "bench-task", "", "bench task id")
	if err := fs.Parse(args); err != nil {
		return usageErr(err)
	}
	if fs.NArg() < 1 {
		fmt.Fprint(stderr, agyUsage)
		return errUsage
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
	pc := env.cfg.Provider("agy")
	if !pc.Enabled {
		return &exitError{code: 3, err: errors.New("agy is turned off ([providers.agy] enabled = false)")}
	}
	ac, err := pickProviderAccount(env.cfg, "agy", account)
	if err != nil {
		return badArg(err)
	}
	o.Account = ac.Key
	aenv := agyAccountEnv(ac)
	bin := pc.Bin
	if bin == "" {
		if bin, err = agyLocate(grokHome()); err != nil {
			return &exitError{code: 3, err: err}
		}
	}
	ctx := context.Background()
	cli := &agycli.Client{Bin: bin, TTL: -1, Env: aenv}
	o.Model, o.Effort = model, effort
	if model == "" || effort == "" {
		if cur, merr := cli.Model(ctx); merr == nil {
			if o.Model == "" {
				o.Model = cur.ID
			}
			if o.Effort == "" {
				o.Effort = cur.Effort
			}
		}
	}
	group := agyprov.QuotaGroup(o.Model)
	before, berr := cli.Usage(ctx)

	rctx := ctx
	if timeout > 0 {
		var cancel context.CancelFunc
		rctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(rctx, bin, agyRunArgs(prompt, model, effort, resume, yolo, pc.RemoteControl)...)
	cmd.Dir = dir
	cmd.Env = aenv
	cmd.Stderr = stderr
	cmd.WaitDelay = 2 * time.Second
	start := time.Now()
	out, runErr := cmd.Output()
	wall := time.Since(start)
	if rctx.Err() != nil {
		return &exitError{code: 1, err: fmt.Errorf("agy run: timed out after %s", timeout)}
	}
	var ee *exec.ExitError
	if runErr != nil && !errors.As(runErr, &ee) {
		return &exitError{code: 1, err: fmt.Errorf("agy run: %w", runErr)}
	}
	run, perr := agycli.ParseRun(bytes.TrimSpace(out))
	if perr != nil {
		if runErr != nil {
			return &exitError{code: 1, err: fmt.Errorf("agy run: %w", runErr)}
		}
		return &exitError{code: 1, err: perr}
	}
	var text struct {
		Response string `json:"response"`
	}
	_ = json.Unmarshal(bytes.TrimSpace(out), &text)

	o.StartedAt = start.UTC()
	o.TokensIn, o.TokensOut = run.Usage.InputTokens, run.Usage.OutputTokens
	o.TokensCached, o.TokensThinking = run.Usage.CacheReadTokens, run.Usage.ThinkingTokens
	o.DurationMS = wall.Milliseconds()
	if run.DurationSeconds > 0 {
		o.DurationMS = int64(math.Round(run.DurationSeconds * 1000))
	}
	if o.JobRef == "" {
		o.JobRef = run.ConversationID
	}
	// The quota used is the 5-hour bucket's change over the run: an estimate (other work on
	// the same account in the meantime counts too); a reset in between leaves it unknown.
	if berr == nil {
		if after, aerr := cli.Usage(ctx); aerr == nil {
			b, ok1 := agyFiveHourUsed(before, group)
			a, ok2 := agyFiveHourUsed(after, group)
			if d := math.Round((a-b)*1e4) / 1e4; ok1 && ok2 && d >= 0 {
				o.QuotaPct, o.QuotaEst = &d, true
			}
		}
	}
	rec, recErr := recordProviderRun(env, o)
	if recErr != nil {
		fmt.Fprintf(stderr, "wy agy: job not recorded: %v\n", recErr)
	}
	if asJSON {
		v := struct {
			Response string           `json:"response"`
			Run      agycli.RunResult `json:"run"`
			Job      *jobs.Outcome    `json:"job"`
		}{Response: text.Response, Run: run}
		if recErr == nil {
			v.Job = &rec
		}
		if err := json.NewEncoder(stdout).Encode(v); err != nil {
			return err
		}
	} else {
		fmt.Fprintln(stdout, strings.TrimRight(text.Response, "\n"))
		quota := "quota unknown"
		if o.QuotaPct != nil {
			quota = fmt.Sprintf("about %.2f%% of the 5-hour quota", *o.QuotaPct)
		}
		fmt.Fprintf(stderr, "agy conversation %s (%d turns, %d tokens, %s)\n", jobDash(run.ConversationID),
			run.NumTurns, run.Usage.TotalTokens, quota)
		if recErr == nil {
			fmt.Fprintf(stderr, "wy job %s\n", rec.RecordID)
		}
	}
	if runErr != nil {
		return &exitError{code: 1, err: fmt.Errorf("agy run: %w", runErr)}
	}
	if run.Status != "" && run.Status != "success" {
		return &exitError{code: 1, err: fmt.Errorf("agy run: status %s", run.Status)}
	}
	return nil
}

// runAgyRC is `wy agy rc status|stop [--account K]`: agy's remote-control daemon for one
// account, run with that account's environment. It starts nothing.
func runAgyRC(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || (args[0] != "status" && args[0] != "stop") {
		fmt.Fprint(stderr, agyUsage)
		return errUsage
	}
	sub := args[0]
	fs := flag.NewFlagSet("agy rc "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var account string
	fs.StringVar(&account, "account", "", "agy account key (default: the default account)")
	if err := fs.Parse(args[1:]); err != nil {
		return usageErr(err)
	}
	if fs.NArg() != 0 {
		return errUsage
	}
	cfg, _, _ := loadProviderConfig()
	pc := cfg.Provider("agy")
	ac, err := pickProviderAccount(cfg, "agy", account)
	if err != nil {
		return badArg(err)
	}
	bin := pc.Bin
	if bin == "" {
		if bin, err = agyLocate(grokHome()); err != nil {
			return &exitError{code: 3, err: err}
		}
	}
	cli := &agycli.Client{Bin: bin, TTL: -1, Env: agyAccountEnv(ac)}
	r, err := cli.Run(context.Background(), "remote-control", sub)
	if err != nil {
		return &exitError{code: 1, err: err}
	}
	fmt.Fprint(stdout, r.Out)
	if r.Out != "" && !strings.HasSuffix(r.Out, "\n") {
		fmt.Fprintln(stdout)
	}
	if r.Exit != 0 {
		return &exitError{code: 1, err: fmt.Errorf("agy remote-control %s: exit %d", sub, r.Exit)}
	}
	return nil
}
