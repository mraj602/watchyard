package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/identity"
	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/paths"
	"github.com/mraj602/watchyard/internal/provider/capability"
)

const jobUsage = `usage: wy job record --provider claude|grok|agy|codex [--source lane|bench] [--id ID]
                     [--account A] [--model M] [--effort E] [--task-kind K] [--job-ref R]
                     [--bench-task T] [--tokens-in N] [--tokens-out N] [--tokens-cached N]
                     [--tokens-thinking N] [--cost-usd X] [--quota-pct X] [--quota-est]
                     [--duration 90s] [--started-at RFC3339] [--json]
       wy job verdict <id> pass|fail|partial --by test|reviewer:<handle>|self [--json]
       wy job verdict <id> --override pass|fail [--json]
       wy job list [--json]
       wy job measure [--window 30d] [--min-samples N] [--json]
       wy job facts [--json]

Records jobs handed to a provider model and the verdicts given on them, in this machine's
state folder (<state>/jobs/outcomes.jsonl). "measure" counts them per provider, model and
task kind; "facts" prints the capability facts (prices, efforts, context sizes). Task kinds
are config (tasks.kinds). See docs/providers.md, Jobs.
`

// jobDirs resolves the folders the job store and config live in (a seam for tests).
var jobDirs = func() (paths.Dirs, error) { return paths.Resolve(paths.FromOS()) }

// jobGetenv reads WY_JOB_ID (a seam for tests).
var jobGetenv = os.Getenv

func runJob(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(stderr, jobUsage)
		return errUsage
	}
	switch args[0] {
	case "record":
		return runJobRecord(args[1:], stdout, stderr)
	case "verdict":
		return runJobVerdict(args[1:], stdout, stderr)
	case "list":
		return runJobList(args[1:], stdout, stderr)
	case "measure":
		return runJobMeasure(args[1:], stdout, stderr)
	case "facts":
		return runJobFacts(args[1:], stdout, stderr)
	case "-h", "--help", "help":
		fmt.Fprint(stdout, jobUsage)
		return nil
	}
	fmt.Fprintf(stderr, "wy job: unknown subcommand %q\n%s", args[0], jobUsage)
	return errUsage
}

// jobEnv is the config and store the job commands use.
type jobEnv struct {
	dirs  paths.Dirs
	cfg   config.Config
	store *jobs.Store
}

func openJobEnv() (*jobEnv, error) {
	d, err := jobDirs()
	if err != nil {
		return nil, err
	}
	cfg := config.Defaults()
	if cf, err := config.Load(d.Config.Path); err == nil {
		if c, terr := cf.Typed(); terr == nil {
			cfg = c
		}
	}
	return &jobEnv{dirs: d, cfg: cfg, store: jobs.Open(d.State.Path)}, nil
}

// checkTaskKind accepts "" and the configured kinds.
func (e *jobEnv) checkTaskKind(kind string) error {
	if kind == "" || e.cfg.ValidTaskKind(kind) {
		return nil
	}
	return fmt.Errorf("unknown task kind %q; configured kinds: %s (wy config set tasks.kinds ...)",
		kind, strings.Join(e.cfg.Tasks.Kinds, ", "))
}

func (e *jobEnv) machine() string {
	m, err := identity.LoadOrCreateMachine(e.dirs.State.Path, identity.MachineOptions{})
	if err != nil {
		return ""
	}
	return m.ID
}

// optFloat is a flag that may be left unset (null).
type optFloat struct{ v *float64 }

func (f *optFloat) String() string {
	if f.v == nil {
		return ""
	}
	return strconv.FormatFloat(*f.v, 'f', -1, 64)
}

func (f *optFloat) Set(s string) error {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return fmt.Errorf("want a number, 0 or more")
	}
	f.v = &v
	return nil
}

func runJobRecord(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("job record", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var o jobs.Outcome
	var cost, quota optFloat
	var dur time.Duration
	var started string
	var asJSON bool
	fs.StringVar(&o.RecordID, "id", "", "record id (default: a new one)")
	fs.StringVar(&o.Provider, "provider", "", "claude, grok, agy or codex")
	fs.StringVar(&o.Account, "account", "default", "provider account key")
	fs.StringVar(&o.Model, "model", "", "model id")
	fs.StringVar(&o.Effort, "effort", "", "reasoning effort")
	fs.StringVar(&o.TaskKind, "task-kind", "", "task kind (tasks.kinds)")
	fs.StringVar(&o.Source, "source", jobs.SourceLane, "lane or bench")
	fs.StringVar(&o.JobRef, "job-ref", "", "the job's reference (session, ticket, branch)")
	fs.StringVar(&o.BenchTask, "bench-task", "", "bench task id")
	fs.Int64Var(&o.TokensIn, "tokens-in", 0, "input tokens")
	fs.Int64Var(&o.TokensOut, "tokens-out", 0, "output tokens")
	fs.Int64Var(&o.TokensCached, "tokens-cached", 0, "cache-read tokens")
	fs.Int64Var(&o.TokensThinking, "tokens-thinking", 0, "thinking tokens")
	fs.Var(&cost, "cost-usd", "cost in USD (unset: unknown)")
	fs.Var(&quota, "quota-pct", "plan quota used, percentage points (unset: unknown)")
	fs.BoolVar(&o.QuotaEst, "quota-est", false, "quota-pct is an estimate")
	fs.DurationVar(&dur, "duration", 0, "how long the job ran")
	fs.StringVar(&started, "started-at", "", "start time, RFC 3339 (default: now)")
	fs.BoolVar(&asJSON, "json", false, "print the record as JSON")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 || o.Provider == "" {
		fmt.Fprint(stderr, jobUsage)
		return errUsage
	}
	if dur < 0 {
		return badArg(errors.New("--duration cannot be negative"))
	}
	if started != "" {
		t, err := time.Parse(time.RFC3339, started)
		if err != nil {
			return badArg(fmt.Errorf("--started-at: want RFC 3339 (2026-11-28T10:00:00Z): %w", err))
		}
		o.StartedAt = t.UTC()
	}
	o.CostUSD, o.QuotaPct, o.DurationMS = cost.v, quota.v, dur.Milliseconds()
	e, err := openJobEnv()
	if err != nil {
		return err
	}
	if err := e.checkTaskKind(o.TaskKind); err != nil {
		return badArg(err)
	}
	o.Machine = e.machine()
	rec, err := e.store.Record(o)
	if err != nil {
		return &exitError{code: 1, err: err}
	}
	if asJSON {
		return json.NewEncoder(stdout).Encode(rec)
	}
	fmt.Fprintln(stdout, rec.RecordID)
	return nil
}

func runJobVerdict(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("job verdict", flag.ContinueOnError)
	fs.SetOutput(stderr)
	by := fs.String("by", "", "who judges: test, reviewer:<handle> or self")
	override := fs.String("override", "", "the owner's verdict (pass or fail); wins over every other")
	asJSON := fs.Bool("json", false, "print the record as JSON")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	var e jobs.VerdictEntry
	switch {
	case *override != "" && len(pos) == 1 && *by == "":
		e = jobs.VerdictEntry{By: jobs.ByOwner, Verdict: *override}
	case *override == "" && len(pos) == 2 && *by != "" && *by != jobs.ByOwner:
		e = jobs.VerdictEntry{By: *by, Verdict: pos[1]}
	default:
		fmt.Fprint(stderr, jobUsage)
		return errUsage
	}
	if err := jobs.ValidVerdictEntry(e.By, e.Verdict); err != nil {
		return badArg(err)
	}
	env, err := openJobEnv()
	if err != nil {
		return err
	}
	rec, err := env.store.AddVerdict(pos[0], e)
	if errors.Is(err, jobs.ErrNotFound) {
		return &exitError{code: 1, err: err}
	}
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(stdout).Encode(rec)
	}
	fmt.Fprintf(stdout, "%s %s (%s)\n", rec.RecordID, rec.Verdict, verdictSummary(rec.Verdicts))
	return nil
}

func verdictSummary(vs []jobs.VerdictEntry) string {
	parts := make([]string, 0, len(vs))
	for _, v := range vs {
		parts = append(parts, v.By+" "+v.Verdict)
	}
	return strings.Join(parts, ", ")
}

func runJobList(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("job list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the records as a JSON array")
	if err := fs.Parse(args); err != nil {
		return usageErr(err)
	}
	if fs.NArg() != 0 {
		fmt.Fprint(stderr, jobUsage)
		return errUsage
	}
	e, err := openJobEnv()
	if err != nil {
		return err
	}
	l, err := e.store.List()
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(stdout).Encode(l)
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tSTARTED\tMODEL\tKIND\tSOURCE\tVERDICT\tTOKENS IN/OUT\tCOST\tDURATION")
	for _, o := range l {
		fmt.Fprintf(tw, "%s\t%s\t%s/%s\t%s\t%s\t%s\t%d/%d\t%s\t%s\n", o.RecordID,
			o.StartedAt.Local().Format("2006-01-02 15:04"), o.Provider, jobDash(o.Model), jobDash(o.TaskKind),
			o.Source, o.Verdict, o.TokensIn, o.TokensOut, money(o.CostUSD),
			(time.Duration(o.DurationMS) * time.Millisecond).Round(time.Second))
	}
	return tw.Flush()
}

func runJobMeasure(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("job measure", flag.ContinueOnError)
	fs.SetOutput(stderr)
	window := fs.String("window", "", "how far back to look (default tasks.window)")
	minSamples := fs.Int("min-samples", 0, "fewest judged jobs a pass rate is shown for (default tasks.min_samples)")
	asJSON := fs.Bool("json", false, "print the measurement as JSON")
	if err := fs.Parse(args); err != nil {
		return usageErr(err)
	}
	if fs.NArg() != 0 || *minSamples < 0 {
		fmt.Fprint(stderr, jobUsage)
		return errUsage
	}
	e, err := openJobEnv()
	if err != nil {
		return err
	}
	label := e.cfg.Tasks.Window
	if *window != "" {
		label = *window
	}
	if label == "" {
		label = "30d"
	}
	w, err := config.ParseTaskWindow(label)
	if err != nil {
		return badArg(err)
	}
	ms := int(e.cfg.Tasks.MinSamples)
	if *minSamples > 0 {
		ms = *minSamples
	}
	l, err := e.store.List()
	if err != nil {
		return err
	}
	m := jobs.Measure(l, jobs.MeasureOptions{Window: w, WindowLabel: label, MinSamples: ms, Now: time.Now()})
	if *asJSON {
		return json.NewEncoder(stdout).Encode(m)
	}
	fmt.Fprintf(stdout, "jobs started in the last %s (pass rate needs %d judged jobs)\n", m.Window, m.MinSamples)
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "MODEL\tKIND\tJOBS\tN\tPASS\tFAIL\tPARTIAL\tPASS RATE\tMEDIAN COST\tMEDIAN QUOTA\tMEDIAN TIME\tLANE\tBENCH")
	for _, g := range m.Groups {
		fmt.Fprintf(tw, "%s/%s\t%s\t%d\t%d\t%d\t%d\t%d\t%s\t%s\t%s\t%s\t%d\t%d\n", g.Provider, jobDash(g.Model),
			jobDash(g.TaskKind), g.Jobs, g.N, g.Pass, g.Fail, g.Partial, optNum(g.PassRate, "%.2f"),
			money(g.MedianCostUSD), optNum(g.MedianQuotaPct, "%.2f%%"), optNum(g.MedianDurationS, "%.0fs"), g.LaneN, g.BenchN)
	}
	return tw.Flush()
}

func runJobFacts(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("job facts", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the facts as a JSON array")
	if err := fs.Parse(args); err != nil {
		return usageErr(err)
	}
	if fs.NArg() != 0 {
		fmt.Fprint(stderr, jobUsage)
		return errUsage
	}
	e, err := openJobEnv()
	if err != nil {
		return err
	}
	facts, err := capability.Facts(e.cfg)
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(stdout).Encode(facts)
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "MODEL\tEFFORTS\tCONTEXT\tUSD/M IN\tOUT\tCACHE READ\tFROM\tSOURCE")
	for _, f := range facts {
		key := f.Key()
		if f.Disabled {
			key += " (disabled)"
		}
		ctx := make([]string, 0, len(f.ContextTokens))
		for _, c := range f.ContextTokens {
			ctx = append(ctx, strconv.FormatInt(c, 10))
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", key, jobDash(strings.Join(f.Efforts, ",")),
			jobDash(strings.Join(ctx, ",")), optNum(f.PriceInput, "%g"), optNum(f.PriceOutput, "%g"),
			optNum(f.PriceCacheRead, "%g"), f.From, jobDash(f.Source))
	}
	return tw.Flush()
}

// badArg is a usage error (exit 2) whose message is printed, unlike errUsage's.
func badArg(err error) error { return &exitError{code: 2, err: err} }

func jobDash(s string) string {
	if s == "" || s == capability.Unknown {
		return "-"
	}
	return s
}

func optNum(v *float64, format string) string {
	if v == nil {
		return "-"
	}
	return fmt.Sprintf(format, *v)
}

func money(v *float64) string { return optNum(v, "$%.4f") }

// recordProviderRun stores the outcome of a `wy grok run` or `wy agy run`. When WY_JOB_ID
// names a record of the same provider, the run's usage is added to it; when it names no
// record, the record is created with that id; when it names another provider's record (a
// Claude job that handed work on), a new record refers to it by job_ref.
func recordProviderRun(e *jobEnv, o jobs.Outcome) (jobs.Outcome, error) {
	o.Machine = e.machine()
	if o.Account == "" {
		o.Account = "default"
	}
	id := strings.TrimSpace(jobGetenv("WY_JOB_ID"))
	if id == "" || !jobs.IDRe.MatchString(id) {
		return e.store.Record(o)
	}
	cur, err := e.store.Get(id)
	switch {
	case errors.Is(err, jobs.ErrNotFound):
		o.RecordID = id
		return e.store.Record(o)
	case err != nil:
		return jobs.Outcome{}, err
	case cur.Provider != o.Provider:
		// The other provider's job is the reference that ties the two together.
		o.JobRef = id
		return e.store.Record(o)
	}
	return e.store.Update(id, func(x *jobs.Outcome) error {
		x.TokensIn += o.TokensIn
		x.TokensOut += o.TokensOut
		x.TokensCached += o.TokensCached
		x.TokensThinking += o.TokensThinking
		x.DurationMS += o.DurationMS
		x.CostUSD = addOpt(x.CostUSD, o.CostUSD)
		x.QuotaPct = addOpt(x.QuotaPct, o.QuotaPct)
		x.QuotaEst = x.QuotaEst || o.QuotaEst
		for _, f := range []struct {
			dst *string
			v   string
		}{{&x.Model, o.Model}, {&x.Effort, o.Effort},
			{&x.TaskKind, o.TaskKind}, {&x.JobRef, o.JobRef}, {&x.BenchTask, o.BenchTask}} {
			if *f.dst == "" {
				*f.dst = f.v
			}
		}
		return nil
	})
}

func addOpt(a, b *float64) *float64 {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	v := *a + *b
	return &v
}
