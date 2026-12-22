package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/grokcli"
	"github.com/mraj602/watchyard/internal/grokpeer"
	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/paths"
)

const grokUsage = `usage: wy grok run [--dir D] [--model M] [--effort E] [--max-turns N] [--yolo]
                   [--resume ID] [--name N] [--timeout 30m] [--json] [--account K]
                   [--task-kind K] [--source lane|bench] [--job-ref R] [--bench-task T]
                   <prompt | ->
       wy grok status [--account K]
       wy grok usage [id] [--account K]
       wy grok list | forget <id> | adopt <id> [--dir D] [--name N] [--yolo] [--account K]
       wy grok account add <key> [--home DIR] | list

Runs xAI's Grok Build CLI headlessly and prints its answer, so a Claude session (or an
orchestrator) can hand work to Grok. "-" reads the prompt from stdin. With --task-kind, or
with $WY_JOB_ID set, the run is also recorded as a job (wy job list). --account K runs as
another grok login (wy grok account add); without it the default login is used. See docs/grok.md.
`

// Seams for tests.
var (
	grokHome   = func() string { return paths.FromOS().Home }
	grokLocate = grokcli.Locate
)

func runGrok(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(stderr, grokUsage)
		return errUsage
	}
	switch args[0] {
	case "run":
		return runGrokRun(args[1:], stdout, stderr)
	case "status":
		return runGrokStatus(args[1:], stdout, stderr)
	case "account":
		return runProviderAccount("grok", args[1:], stdout, stderr)
	case "usage":
		return runGrokUsage(args[1:], stdout, stderr)
	case "drain", "list", "forget", "adopt":
		return runGrokPeer(args[0], args[1:], stdout, stderr)
	case "-h", "--help":
		fmt.Fprint(stdout, grokUsage)
		return nil
	}
	fmt.Fprintf(stderr, "wy grok: unknown subcommand %q\n%s", args[0], grokUsage)
	return errUsage
}

func runGrokStatus(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("grok status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	acct := fs.String("account", "", "grok account key (default: the default login)")
	if err := fs.Parse(args); err != nil {
		return usageErr(err)
	}
	if fs.NArg() != 0 {
		return errUsage
	}
	ac, err := resolveProviderAccount("grok", *acct)
	if err != nil {
		return badArg(err)
	}
	bin, err := grokLocate(grokHome())
	if err != nil {
		return &exitError{code: 3, err: err}
	}
	st, err := grokcli.Check(context.Background(), bin, grokAccountEnv(ac))
	if err != nil {
		return &exitError{code: 1, err: err}
	}
	fmt.Fprintf(stdout, "grok   %s\npath   %s\nsigned in  %v\n", st.Version, st.Path, st.Authenticated)
	if !st.Authenticated {
		if len(grokAccountEnv(ac)) > 0 {
			fmt.Fprintf(stdout, "next: run `GROK_HOME=%s grok login --device-auth` on this machine (an interactive sign-in only the account owner can do)\n", ac.Home)
		} else {
			fmt.Fprintln(stdout, "next: run `grok login --device-auth` on this machine (an interactive sign-in only the account owner can do)")
		}
		return &exitError{code: 4}
	}
	return nil
}

func runGrokRun(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("grok run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var o grokcli.Options
	var asJSON bool
	fs.StringVar(&o.Dir, "dir", "", "working directory")
	fs.StringVar(&o.Model, "model", "", "model id")
	fs.StringVar(&o.Effort, "effort", "", "reasoning effort")
	fs.IntVar(&o.MaxTurns, "max-turns", 0, "max agentic turns")
	fs.BoolVar(&o.Yolo, "yolo", false, "auto-approve all tool calls")
	fs.StringVar(&o.SessionID, "resume", "", "resume a Grok session id")
	fs.DurationVar(&o.Timeout, "timeout", 0, "overall timeout")
	fs.BoolVar(&asJSON, "json", false, "print the result as JSON")
	var name string
	fs.StringVar(&name, "name", "", "name of the session in `wy peers list`")
	job := jobs.Outcome{Provider: "grok", Account: "default"}
	var acctKey string
	fs.StringVar(&acctKey, "account", "", "grok account key (default: the default login; wy grok account add)")
	fs.StringVar(&job.TaskKind, "task-kind", "", "record the run as a job of this kind (tasks.kinds)")
	fs.StringVar(&job.Source, "source", jobs.SourceLane, "job source: lane or bench")
	fs.StringVar(&job.JobRef, "job-ref", "", "the job's reference (default: the grok session id)")
	fs.StringVar(&job.BenchTask, "bench-task", "", "bench task id")
	if err := fs.Parse(args); err != nil {
		return usageErr(err)
	}
	ac, aerr := resolveProviderAccount("grok", acctKey)
	if aerr != nil {
		return badArg(aerr)
	}
	job.Account = ac.Key
	genv := grokAccountEnv(ac)
	// A job is recorded only when asked for (--task-kind) or inside a job ($WY_JOB_ID);
	// otherwise the run behaves exactly as before.
	var jenv *jobEnv
	if job.TaskKind != "" || strings.TrimSpace(jobGetenv("WY_JOB_ID")) != "" {
		var err error
		if jenv, err = openJobEnv(); err != nil {
			return err
		}
		if err := jenv.checkTaskKind(job.TaskKind); err != nil {
			return badArg(err)
		}
		if job.Source != jobs.SourceLane && job.Source != jobs.SourceBench {
			return badArg(fmt.Errorf("--source: want lane or bench, not %q", job.Source))
		}
	}
	if fs.NArg() < 1 {
		fmt.Fprint(stderr, grokUsage)
		return errUsage
	}
	o.Prompt = strings.Join(fs.Args(), " ")
	if o.Prompt == "-" {
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 4<<20))
		if err != nil {
			return err
		}
		o.Prompt = string(b)
	}
	bin, err := grokLocate(grokHome())
	if err != nil {
		return &exitError{code: 3, err: err}
	}
	host := grokHost()
	if o.SessionID != "" {
		// A resumed session is busy while this turn runs; messages sent meanwhile queue and
		// are delivered when it ends.
		if l, lerr := host.Hold(o.SessionID); lerr == nil {
			defer func() {
				l.Unlock()
				_ = host.Drain(context.Background(), o.SessionID)
			}()
		} else {
			return &exitError{code: 1, err: fmt.Errorf("session %s is busy (another run or a delivered message holds it); retry when it ends", o.SessionID)}
		}
	}
	var prior *grokcli.SessionUsage
	if jenv != nil && o.SessionID != "" {
		// A resumed session's usage is cumulative; only this run's share is recorded.
		if u, uerr := grokcli.UsageOf(context.Background(), bin, genv, o.SessionID); uerr == nil {
			prior = &u
		}
	}
	start := time.Now()
	res, err := grokcli.Run(context.Background(), bin, genv, o)
	wall := time.Since(start)
	if err != nil {
		code := 1
		if err == grokcli.ErrNotAuthenticated {
			code = 4
		}
		return &exitError{code: code, err: err}
	}
	if res.SessionID != "" {
		dir := o.Dir
		if dir == "" {
			dir, _ = os.Getwd()
		}
		if _, rerr := host.RegisterIn(ac.Key, res.SessionID, dir, name, o, res); rerr != nil {
			fmt.Fprintf(stderr, "wy grok: session not registered as a peer: %v\n", rerr)
		}
	}
	jobID := ""
	if jenv != nil {
		job.Model, job.Effort = o.Model, o.Effort
		job.StartedAt, job.DurationMS = start.UTC(), wall.Milliseconds()
		if job.JobRef == "" {
			job.JobRef = res.SessionID
		}
		grokJobUsage(&job, bin, genv, res, prior)
		if rec, rerr := recordProviderRun(jenv, job); rerr != nil {
			fmt.Fprintf(stderr, "wy grok: job not recorded: %v\n", rerr)
		} else {
			jobID = rec.RecordID
		}
	}
	if asJSON {
		if jobID == "" {
			return json.NewEncoder(stdout).Encode(res)
		}
		return json.NewEncoder(stdout).Encode(struct {
			*grokcli.Result
			JobID string `json:"job_id"`
		}{res, jobID})
	}
	fmt.Fprintln(stdout, strings.TrimRight(res.Text, "\n"))
	if res.SessionID != "" {
		fmt.Fprintf(stderr, "grok session %s (%d turns, %d tokens)\n", res.SessionID, res.NumTurns, res.Tokens)
	}
	if jobID != "" {
		fmt.Fprintf(stderr, "wy job %s\n", jobID)
	}
	return nil
}

// grokJobUsage fills a job's tokens and cost from `grok usage <session>` (minus the usage
// the session had before a resumed run); without it, from the run's own JSON.
func grokJobUsage(job *jobs.Outcome, bin string, env []string, res *grokcli.Result, prior *grokcli.SessionUsage) {
	var u grokcli.SessionUsage
	var err error = errors.New("no session")
	if res.SessionID != "" {
		u, err = grokcli.UsageOf(context.Background(), bin, env, res.SessionID)
	}
	if err != nil {
		// The run's JSON has only a total, not the in/out split: tokens stay 0.
		if res.CostUSD > 0 {
			c := res.CostUSD
			job.CostUSD = &c
		}
		return
	}
	if prior != nil {
		u.InputTokens -= prior.InputTokens
		u.OutputTokens -= prior.OutputTokens
		u.CachedTokens -= prior.CachedTokens
		u.CostTicks -= prior.CostTicks
	}
	if job.Model == "" {
		job.Model = u.Model
	}
	job.TokensIn = max(0, int64(u.InputTokens))
	job.TokensOut = max(0, int64(u.OutputTokens))
	job.TokensCached = max(0, int64(u.CachedTokens))
	switch {
	case u.CostTicks > 0:
		c := u.CostUSD()
		job.CostUSD = &c
	case res.CostUSD > 0:
		c := res.CostUSD
		job.CostUSD = &c
	}
}

// grokHost is the Grok peers host of this machine; a variable so tests use a temp state dir.
var grokHost = func() *grokpeer.Host {
	dirs, err := paths.Resolve(paths.FromOS())
	if err != nil {
		return &grokpeer.Host{State: os.TempDir(), AccountEnv: grokPeerEnv}
	}
	return &grokpeer.Host{State: dirs.State.Path, AccountEnv: grokPeerEnv}
}

// grokPeerEnv is the environment of a peer-delivered run for a grok account key; an account
// that is no longer in config falls back to the default login's environment.
func grokPeerEnv(account string) []string {
	ac, err := resolveProviderAccount("grok", account)
	if err != nil {
		return nil
	}
	return grokAccountEnv(ac)
}

// runGrokPeer is drain (internal, started detached by a delivery), list, forget and adopt.
func runGrokPeer(sub string, args []string, stdout, stderr io.Writer) error {
	h := grokHost()
	switch sub {
	case "list":
		for _, r := range h.Records() {
			st := "idle"
			if h.Busy(r.ID) {
				st = "busy"
			}
			acct := r.Account
			if acct == "" {
				acct = "default"
			}
			fmt.Fprintf(stdout, "%s\t%s\t%s\t%d queued\t%s\t%s\n", r.ID, st, r.Name, h.Pending(r.ID), r.Dir, acct)
		}
		return nil
	case "forget", "drain":
		if len(args) != 1 {
			fmt.Fprint(stderr, grokUsage)
			return errUsage
		}
		if sub == "forget" {
			return h.Forget(args[0])
		}
		return h.Drain(context.Background(), args[0])
	}
	// adopt: make an existing Grok session (e.g. started by hand) reachable as a peer.
	fs := flag.NewFlagSet("grok adopt", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var o grokcli.Options
	var dir, name string
	fs.StringVar(&dir, "dir", "", "working directory of the session")
	fs.StringVar(&name, "name", "", "name in `wy peers list`")
	fs.BoolVar(&o.Yolo, "yolo", false, "deliveries run with auto-approve")
	acct := fs.String("account", "", "grok account the session belongs to (default: the default login)")
	if err := fs.Parse(reorderFlags(args)); err != nil || fs.NArg() != 1 {
		fmt.Fprint(stderr, grokUsage)
		return errUsage
	}
	ac, err := resolveProviderAccount("grok", *acct)
	if err != nil {
		return badArg(err)
	}
	r, err := h.RegisterIn(ac.Key, fs.Arg(0), dir, name, o, nil)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "adopted grok session %s as %s\n", r.ID, r.Name)
	return nil
}

// reorderFlags moves the positional arguments after the flags so `adopt <id> --name x` works.
func reorderFlags(args []string) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && a != "--yolo" && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
		} else {
			pos = append(pos, a)
		}
	}
	return append(flags, pos...)
}

// runGrokUsage prints the plan usage (needs Grok's background service) or one session's.
func runGrokUsage(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("grok usage", flag.ContinueOnError)
	fs.SetOutput(stderr)
	acct := fs.String("account", "", "grok account key (default: the default login)")
	if err := fs.Parse(reorderFlags(args)); err != nil {
		return usageErr(err)
	}
	if fs.NArg() > 1 {
		return errUsage
	}
	args = fs.Args()
	ac, err := resolveProviderAccount("grok", *acct)
	if err != nil {
		return badArg(err)
	}
	genv := grokAccountEnv(ac)
	bin, err := grokLocate(grokHome())
	if err != nil {
		return &exitError{code: 3, err: err}
	}
	if len(args) == 1 {
		u, err := grokcli.UsageOf(context.Background(), bin, genv, args[0])
		if err != nil {
			return &exitError{code: 1, err: err}
		}
		fmt.Fprintln(stdout, grokUsageLine(u))
		return nil
	}
	p, err := grokcli.PlanUsage(context.Background(), bin, genv)
	if err == nil && !p.Available {
		err = errors.New(p.Note)
	}
	if err != nil {
		return &exitError{code: 1, err: err}
	}
	fmt.Fprintln(stdout, p.Text)
	return nil
}

func grokUsageLine(u grokcli.SessionUsage) string {
	return fmt.Sprintf("%d turns, %d model calls, %d tokens (%d in, %d out, %d cached), about $%.3f, %s",
		u.Turns, u.Calls, u.TotalTokens, u.InputTokens, u.OutputTokens, u.CachedTokens, u.CostUSD(), u.Model)
}
