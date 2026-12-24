package main

// `wy bench run` runs the tasks of a benchmark suite on the providers you name, each in a
// fresh scratch copy of the task's repo (never your own repo), judges the result with the
// task's check script and records a job per run (source=bench, verdict by test). It never
// picks a provider for you: a non-Claude provider runs only when named with --provider.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/bench"
	"github.com/mraj602/watchyard/internal/jobs"
)

const benchUsage = `usage: wy bench run [--suite DIR] [--provider P [--model M]]... [--dry-run] [--json]
Runs every task of a benchmark suite on each named provider (grok, agy or codex) in a fresh scratch
copy of the task's repo, runs the task's check script, and records one job per run
(source=bench, judged by the test). --suite defaults to the bench folder in the config
folder; examples/bench in the source tree is a starting point. A --model applies to the
--provider before it. A non-Claude provider runs only when named here: it is never picked
automatically. claude is not run by wy bench; record Claude runs with wy job record.
The suite's spend_cap_usd limits the estimated cost; a plan over it is refused and
nothing runs. --dry-run prints the plan and the estimate only. An empty suite exits 0.
`

// benchRunner runs one task on one provider inside dir and returns the recorded job id.
// A test replaces it.
var benchRunner = func(ctx context.Context, r bench.Run, t bench.Task, dir string) (string, error) {
	flags := []string{"--dir", dir, "--json", "--task-kind", t.Kind, "--source", jobs.SourceBench,
		"--bench-task", t.Name, "--timeout", t.Timeout.String(), "--yolo"}
	if r.Model != "" {
		flags = append(flags, "--model", r.Model)
	}
	flags = append(flags, "--", t.PromptText) // a prompt may start with "-"
	var out bytes.Buffer
	var errb bytes.Buffer
	switch r.Provider {
	case "grok":
		if err := runGrokRun(flags, &out, &errb); err != nil {
			return benchJobID(out.Bytes()), withStderr(err, &errb)
		}
	case "agy":
		if err := runAgyRun(flags, &out, &errb); err != nil {
			return benchJobID(out.Bytes()), withStderr(err, &errb)
		}
	case "codex":
		// The scratch copy of a task repo need not be a git repository.
		if err := runCodexRun(append([]string{"--skip-git-repo-check"}, flags...), &out, &errb); err != nil {
			return benchJobID(out.Bytes()), withStderr(err, &errb)
		}
	default:
		return "", fmt.Errorf("wy bench does not run provider %q", r.Provider)
	}
	id := benchJobID(out.Bytes())
	if id == "" {
		return "", errors.New("the run recorded no job")
	}
	return id, nil
}

func withStderr(err error, b *bytes.Buffer) error {
	if s := strings.TrimSpace(b.String()); s != "" {
		return fmt.Errorf("%w: %s", err, s)
	}
	return err
}

// benchJobID reads the job id out of a run's --json output (grok: job_id; agy and codex: job.record_id).
func benchJobID(b []byte) string {
	var v struct {
		JobID string `json:"job_id"`
		Job   *struct {
			RecordID string `json:"record_id"`
		} `json:"job"`
	}
	if json.Unmarshal(b, &v) != nil {
		return ""
	}
	if v.JobID != "" {
		return v.JobID
	}
	if v.Job != nil {
		return v.Job.RecordID
	}
	return ""
}

// benchResult is one run in the output.
type benchResult struct {
	Task     string   `json:"task"`
	Provider string   `json:"provider"`
	Model    string   `json:"model,omitempty"`
	Kind     string   `json:"task_kind"`
	Status   string   `json:"status"` // pass, fail, error or skipped
	JobID    string   `json:"job_id,omitempty"`
	CostUSD  *float64 `json:"cost_usd,omitempty"`
	Est      float64  `json:"est_cost_usd"`
	Note     string   `json:"note,omitempty"`
}

type benchDoc struct {
	Suite      string        `json:"suite"`
	DryRun     bool          `json:"dry_run"`
	CapUSD     float64       `json:"spend_cap_usd"`
	EstTotal   float64       `json:"est_total_usd"`
	SpentUSD   float64       `json:"spent_usd"`
	Runs       []benchResult `json:"runs"`
	Passed     int           `json:"passed"`
	Failed     int           `json:"failed"`
	Errored    int           `json:"errored"`
	Skipped    int           `json:"skipped"`
	Message    string        `json:"message,omitempty"`
	StoppedFor string        `json:"stopped_for,omitempty"`
}

func runBench(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(stderr, benchUsage)
		return errUsage
	}
	if args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(stdout, benchUsage)
		return nil
	}
	if args[0] != "run" {
		fmt.Fprint(stderr, benchUsage)
		return errUsage
	}
	fs := flag.NewFlagSet("bench run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	suiteDir := fs.String("suite", "", "suite folder (default: bench in the config folder)")
	dry := fs.Bool("dry-run", false, "print the plan and the estimated cost only")
	asJSON := fs.Bool("json", false, "print the result as JSON")
	var targets []bench.Target
	fs.Func("provider", "provider to run the tasks on (grok, agy or codex); repeatable", func(v string) error {
		targets = append(targets, bench.Target{Provider: v})
		return nil
	})
	var modelErr error
	fs.Func("model", "model for the provider named before it", func(v string) error {
		if len(targets) == 0 {
			modelErr = errors.New("--model must come after the --provider it applies to")
			return modelErr
		}
		targets[len(targets)-1].Model = v
		return nil
	})
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, benchUsage)
			return nil
		}
		return usageErr(err)
	}
	if fs.NArg() != 0 {
		fmt.Fprint(stderr, benchUsage)
		return errUsage
	}
	if len(targets) == 0 {
		return badArg(errors.New("name at least one --provider (grok, agy or codex); wy bench never picks a provider"))
	}
	for _, t := range targets {
		switch t.Provider {
		case "grok", "agy", "codex":
		case "claude":
			return badArg(errors.New("wy bench does not run claude; record Claude runs with `wy job record`"))
		default:
			return badArg(fmt.Errorf("unknown provider %q (want grok, agy or codex)", t.Provider))
		}
	}
	e, err := openJobEnv()
	if err != nil {
		return err
	}
	for _, t := range targets {
		if p := e.cfg.Provider(t.Provider); !p.Enabled {
			return badArg(fmt.Errorf("provider %s is disabled (providers.%s.enabled)", t.Provider, t.Provider))
		}
	}
	dir := *suiteDir
	if dir == "" {
		dir = filepath.Join(e.dirs.Config.Path, "bench")
	}
	// Absolute: each task's check runs with the scratch repo as its working folder, where a
	// relative path to the script finds nothing (every run was judged a fail).
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	suite, err := bench.LoadSuite(dir)
	if err != nil {
		return badArg(fmt.Errorf("suite %s: %w (examples/bench in the source tree is a starting point)", dir, err))
	}
	doc := benchDoc{Suite: suite.Dir, DryRun: *dry, CapUSD: suite.SpendCapUSD, Runs: []benchResult{}}
	if len(suite.Tasks) == 0 {
		doc.Message = "the suite has no tasks enabled (suite.toml: tasks = [...]); nothing to run"
		return finishBench(stdout, doc, *asJSON, nil)
	}
	plan, total, perr := bench.Plan(suite, targets)
	doc.EstTotal = total
	byName := map[string]bench.Task{}
	for _, t := range suite.Tasks {
		byName[t.Name] = t
	}
	for _, r := range plan {
		doc.Runs = append(doc.Runs, benchResult{Task: r.Task, Provider: r.Provider, Model: r.Model,
			Kind: byName[r.Task].Kind, Status: "planned", Est: r.EstCostUSD})
	}
	if perr != nil {
		if !errors.Is(perr, bench.ErrSpendCap) {
			return perr
		}
		doc.Message = fmt.Sprintf("refused: the plan estimates $%.2f for %d runs, over the suite's spend cap of $%.2f; nothing ran. Lower the targets or tasks, or raise spend_cap_usd in suite.toml.",
			total, len(plan), suite.SpendCapUSD)
		for i := range doc.Runs {
			doc.Runs[i].Status = "skipped"
		}
		doc.Skipped = len(doc.Runs)
		if err := finishBench(stdout, doc, *asJSON, nil); err != nil {
			return err
		}
		return exitWith(2, errors.New(doc.Message))
	}
	if *dry {
		return finishBench(stdout, doc, *asJSON, nil)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	bud := bench.Budget{Cap: suite.SpendCapUSD}
	for i, r := range plan {
		res := &doc.Runs[i]
		if ctx.Err() != nil {
			res.Status, res.Note = "skipped", "interrupted"
			doc.StoppedFor = "interrupted"
			continue
		}
		if err := bud.CanStart(r.EstCostUSD); err != nil {
			res.Status, res.Note = "skipped", err.Error()
			doc.StoppedFor = "spend cap"
			continue
		}
		benchOne(ctx, e, byName[r.Task], r, res, &bud)
	}
	doc.SpentUSD = bud.Spent
	return finishBench(stdout, doc, *asJSON, stderr)
}

// benchOne runs one task in a scratch copy, checks it and records the verdict.
func benchOne(ctx context.Context, e *jobEnv, t bench.Task, r bench.Run, res *benchResult, bud *bench.Budget) {
	tmp := filepath.Join(e.dirs.State.Path, "tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		res.Status, res.Note = "error", err.Error()
		return
	}
	scratch, err := os.MkdirTemp(tmp, "bench-"+t.Name+"-")
	if err != nil {
		res.Status, res.Note = "error", err.Error()
		return
	}
	defer os.RemoveAll(scratch)
	if err := prepareScratch(ctx, t, scratch); err != nil {
		res.Status, res.Note = "error", "scratch repo: "+err.Error()
		return
	}
	id, rerr := benchRunner(ctx, r, t, scratch)
	res.JobID = id
	if id != "" {
		if o, gerr := e.store.Get(id); gerr == nil && o.CostUSD != nil {
			res.CostUSD = o.CostUSD
		}
	}
	if res.CostUSD != nil {
		bud.Add(*res.CostUSD)
	} else {
		bud.Add(r.EstCostUSD)
	}
	if rerr != nil {
		res.Status, res.Note = "error", "provider run: "+rerr.Error()
		if id == "" {
			return
		}
	}
	verdict := jobs.Fail
	if rerr == nil {
		if cerr := runCheck(ctx, t, scratch); cerr == nil {
			verdict = jobs.Pass
		} else {
			res.Note = "check: " + cerr.Error()
		}
	}
	if rerr == nil {
		res.Status = verdict
	}
	if id != "" {
		if _, err := e.store.AddVerdict(id, jobs.VerdictEntry{By: jobs.ByTest, Verdict: verdict, At: time.Now().UTC()}); err != nil {
			res.Note = strings.TrimSpace(res.Note + " verdict not recorded: " + err.Error())
		}
	}
}

func prepareScratch(ctx context.Context, t bench.Task, scratch string) error {
	git := func(args ...string) error {
		c := exec.CommandContext(ctx, "git", args...)
		c.Dir = scratch
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=bench", "GIT_AUTHOR_EMAIL=bench@example.invalid",
			"GIT_COMMITTER_NAME=bench", "GIT_COMMITTER_EMAIL=bench@example.invalid")
		if out, err := c.CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	if t.Fixture {
		if err := copyTree(filepath.Join(t.Dir, "repo"), scratch); err != nil {
			return err
		}
		for _, a := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-q", "-m", "bench fixture"}} {
			if err := git(a...); err != nil {
				return err
			}
		}
		return nil
	}
	c := exec.CommandContext(ctx, "git", "clone", "-q", "--no-hardlinks", t.Repo, scratch)
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("git clone: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if t.Commit != "" {
		return git("checkout", "-q", t.Commit)
	}
	return nil
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case info.IsDir():
			return os.MkdirAll(target, 0o755)
		case info.Mode().IsRegular():
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(target, b, info.Mode().Perm())
		}
		return nil // links and special files are not copied
	})
}

// runCheck runs the task's check script in the scratch repo; a zero exit is a pass.
func runCheck(ctx context.Context, t bench.Task, scratch string) error {
	script := t.Check
	if !filepath.IsAbs(script) {
		script = filepath.Join(t.Dir, script)
	}
	cctx, cancel := context.WithTimeout(ctx, t.Timeout)
	defer cancel()
	c := exec.CommandContext(cctx, script)
	c.Dir = scratch
	c.Env = append(os.Environ(), "BENCH_TASK_DIR="+t.Dir)
	out, err := c.CombinedOutput()
	if err != nil {
		tail := strings.TrimSpace(string(out))
		if len(tail) > 300 {
			tail = "..." + tail[len(tail)-300:]
		}
		if cctx.Err() != nil {
			return fmt.Errorf("timed out after %s", t.Timeout)
		}
		return fmt.Errorf("%v: %s", err, tail)
	}
	return nil
}

func finishBench(stdout io.Writer, d benchDoc, asJSON bool, _ io.Writer) error {
	for _, r := range d.Runs {
		switch r.Status {
		case jobs.Pass:
			d.Passed++
		case jobs.Fail:
			d.Failed++
		case "error":
			d.Errored++
		}
	}
	if d.Skipped == 0 {
		for _, r := range d.Runs {
			if r.Status == "skipped" {
				d.Skipped++
			}
		}
	}
	if asJSON {
		return json.NewEncoder(stdout).Encode(d)
	}
	if d.Message != "" {
		fmt.Fprintln(stdout, d.Message)
	}
	if len(d.Runs) == 0 {
		return nil
	}
	if d.DryRun {
		fmt.Fprintf(stdout, "plan (dry run): %d runs, estimated $%.2f of a $%.2f cap\n", len(d.Runs), d.EstTotal, d.CapUSD)
	}
	for _, r := range d.Runs {
		m := r.Model
		if m == "" {
			m = "default"
		}
		line := fmt.Sprintf("  %-8s %s/%s  %s  est $%.2f", r.Status, r.Provider, m, r.Task, r.Est)
		if r.JobID != "" {
			line += "  job " + r.JobID
		}
		if r.Note != "" {
			line += "  (" + r.Note + ")"
		}
		fmt.Fprintln(stdout, line)
	}
	if !d.DryRun && d.Message == "" {
		fmt.Fprintf(stdout, "%d passed, %d failed, %d errored, %d skipped; spent about $%.2f of $%.2f\n",
			d.Passed, d.Failed, d.Errored, d.Skipped, d.SpentUSD, d.CapUSD)
		if d.StoppedFor != "" {
			fmt.Fprintf(stdout, "stopped early: %s\n", d.StoppedFor)
		}
	}
	return nil
}
