package main

// `wy fit` prints the measured facts per provider, model and task kind: how many judged
// jobs, the pass rate (blank until min_samples judged jobs), the median cost and minutes,
// and how many of the judged jobs were lane work or benchmark runs. It reads the jobs
// recorded on this machine; with --hub it asks the hub for the same view across machines.
// It states facts only: it does not rank, recommend or describe quality.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"sort"
	"text/tabwriter"
	"time"

	"github.com/mraj602/watchyard/internal/board"
	"github.com/mraj602/watchyard/internal/client"
	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/jobs"
)

const fitUsage = `usage: wy fit [--task-kind <k>] [--provider claude|grok|agy|codex] [--window 30d] [--hub] [--json]
Prints the jobs recorded on this machine (wy job record, wy grok run, wy agy run, wy bench run)
per provider, account, model and task kind: n (judged jobs), pass rate (blank under tasks.min_samples),
median cost, median minutes, lane_n and bench_n. Facts only: nothing here says which provider
is better. --window defaults to tasks.window. --hub reads the same view across machines from
the hub (needs a board token: wy board connect).
`

// fitRow is one line of the fit view.
type fitRow struct {
	Provider      string   `json:"provider"`
	Account       string   `json:"account"`
	Model         string   `json:"model"`
	TaskKind      string   `json:"task_kind"`
	N             int      `json:"n"`
	PassRate      *float64 `json:"pass_rate"`
	MedianCostUSD *float64 `json:"median_cost_usd"`
	MedianMinutes *float64 `json:"median_minutes"`
	LaneN         int      `json:"lane_n"`
	BenchN        int      `json:"bench_n"`
}

// fitDoc is the --json shape.
type fitDoc struct {
	Source     string   `json:"source"` // local or hub
	Window     string   `json:"window"`
	MinSamples int      `json:"min_samples"`
	Rows       []fitRow `json:"rows"`
}

// fitFromMeasurement keeps the groups that match kind and provider, in provider, model, kind
// order.
func fitFromMeasurement(source string, m jobs.Measurement, kind, provider string) fitDoc {
	d := fitDoc{Source: source, Window: m.Window, MinSamples: m.MinSamples, Rows: []fitRow{}}
	for _, g := range m.Groups {
		if (kind != "" && g.TaskKind != kind) || (provider != "" && g.Provider != provider) {
			continue
		}
		r := fitRow{Provider: g.Provider, Account: g.Account, Model: g.Model, TaskKind: g.TaskKind, N: g.N, PassRate: g.PassRate,
			MedianCostUSD: g.MedianCostUSD, LaneN: g.LaneN, BenchN: g.BenchN}
		if g.MedianDurationS != nil {
			v := *g.MedianDurationS / 60
			r.MedianMinutes = &v
		}
		d.Rows = append(d.Rows, r)
	}
	sort.SliceStable(d.Rows, func(i, j int) bool {
		a, b := d.Rows[i], d.Rows[j]
		if a.Provider != b.Provider {
			return a.Provider < b.Provider
		}
		if a.Account != b.Account {
			return a.Account < b.Account
		}
		if a.Model != b.Model {
			return a.Model < b.Model
		}
		return a.TaskKind < b.TaskKind
	})
	return d
}

// fitHub reads /v1/fit; a test replaces it.
var fitHub = func(ctx context.Context, cfg config.Config, stateDir string, q url.Values) (jobs.Measurement, error) {
	var m jobs.Measurement
	if cfg.Hub.URL == "" {
		return m, exitWith(4, errors.New("no hub is set (hub.url); connect to one with `wy connect` first"))
	}
	hubURL, _, err := client.CheckURL(cfg.Hub.URL, cfg.Hub.InsecureLAN)
	if err != nil {
		return m, exitWith(4, fmt.Errorf("hub.url: %v", err))
	}
	tok, err := board.LoadToken(stateDir, cfg.Hub.URL)
	if err != nil {
		if !errors.Is(err, board.ErrNoToken) {
			return m, err
		}
		return m, exitWith(4, errors.New("this machine has no token that can read the hub; run `wy board connect`, then try again"))
	}
	hub, err := client.ForConfig(cfg, tok.Token)
	if err != nil {
		return m, fmt.Errorf("hub.dial: %w", err)
	}
	hub.BaseURL = hubURL
	raw, err := hub.Fit(ctx, q)
	if err != nil {
		var se *client.StatusError
		if errors.As(err, &se) && se.Status == http.StatusNotFound {
			return m, exitWith(5, fmt.Errorf("the hub at %s is too old for wy fit (needs schema v26)", hubURL))
		}
		return m, exitWith(5, fmt.Errorf("the hub at %s did not answer /v1/fit: %v", hubURL, err))
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, fmt.Errorf("hub /v1/fit: %w", err)
	}
	return m, nil
}

func runFit(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("fit", flag.ContinueOnError)
	fs.SetOutput(stderr)
	kind := fs.String("task-kind", "", "only this task kind")
	provider := fs.String("provider", "", "only this provider (claude, grok, agy, codex)")
	window := fs.String("window", "", "how far back to look (default tasks.window)")
	useHub := fs.Bool("hub", false, "read the view across machines from the hub")
	asJSON := fs.Bool("json", false, "print the view as JSON")
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		fmt.Fprint(stdout, fitUsage)
		return nil
	}
	if err := fs.Parse(args); err != nil {
		return usageErr(err)
	}
	if fs.NArg() != 0 {
		fmt.Fprint(stderr, fitUsage)
		return errUsage
	}
	e, err := openJobEnv()
	if err != nil {
		return err
	}
	if err := e.checkTaskKind(*kind); err != nil {
		return badArg(err)
	}
	if *provider != "" {
		ok := false
		for _, id := range config.ProviderIDs {
			ok = ok || id == *provider
		}
		if !ok {
			return badArg(fmt.Errorf("unknown provider %q (want claude, grok, agy or codex)", *provider))
		}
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
	var doc fitDoc
	if *useHub {
		q := url.Values{"window": {label}}
		if *kind != "" {
			q.Set("task_kind", *kind)
		}
		if *provider != "" {
			q.Set("provider", *provider)
		}
		if ms > 0 {
			q.Set("min_samples", fmt.Sprint(ms))
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		m, err := fitHub(ctx, e.cfg, e.dirs.State.Path, q)
		if err != nil {
			return err
		}
		doc = fitFromMeasurement("hub", m, *kind, *provider)
	} else {
		l, err := e.store.List()
		if err != nil {
			return err
		}
		m := jobs.Measure(l, jobs.MeasureOptions{Window: w, WindowLabel: label, MinSamples: ms, Now: time.Now()})
		doc = fitFromMeasurement("local", m, *kind, *provider)
	}
	if *asJSON {
		return json.NewEncoder(stdout).Encode(doc)
	}
	return writeFit(stdout, doc)
}

func writeFit(w io.Writer, d fitDoc) error {
	fmt.Fprintf(w, "jobs started in the last %s, %s (pass rate needs %d judged jobs)\n", d.Window, d.Source, d.MinSamples)
	if len(d.Rows) == 0 {
		fmt.Fprintln(w, "no jobs recorded for this view")
		return nil
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "PROVIDER/MODEL\tACCOUNT\tKIND\tN\tPASS RATE\tMEDIAN COST\tMEDIAN MIN\tLANE_N\tBENCH_N")
	for _, r := range d.Rows {
		fmt.Fprintf(tw, "%s/%s\t%s\t%s\t%d\t%s\t%s\t%s\t%d\t%d\n", r.Provider, jobDash(r.Model), jobDash(r.Account), jobDash(r.TaskKind), r.N,
			optNum(r.PassRate, "%.2f"), money(r.MedianCostUSD), optNum(r.MedianMinutes, "%.1f"), r.LaneN, r.BenchN)
	}
	return tw.Flush()
}
