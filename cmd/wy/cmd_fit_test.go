package main

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/paths"
)

func fitSeed(t *testing.T, d paths.Dirs, provider, model, kind string, n int) {
	t.Helper()
	st := jobs.Open(d.State.Path)
	for i := 0; i < n; i++ {
		at := time.Now().UTC().Add(-time.Duration(i+1) * time.Hour)
		c := 0.5
		o, err := st.Record(jobs.Outcome{RecordID: jobs.NewID(at), Provider: provider, Model: model, TaskKind: kind,
			Source: jobs.SourceBench, StartedAt: at, DurationMS: 120000, CostUSD: &c})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.AddVerdict(o.RecordID, jobs.VerdictEntry{By: jobs.ByTest, Verdict: jobs.Pass, At: at}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFitLocal(t *testing.T) {
	d, _ := jobTest(t)
	fitSeed(t, d, "grok", "g1", "bounded-fix", 2)
	fitSeed(t, d, "agy", "a1", "review", 1)
	code, out, errs := wyRun("fit")
	if code != 0 || !strings.Contains(out, "grok/g1") || !strings.Contains(out, "agy/a1") {
		t.Fatalf("fit: %d %q %q", code, out, errs)
	}
	if strings.Contains(out, "1.00") {
		t.Errorf("pass rate shown under min_samples: %q", out)
	}
	code, out, _ = wyRun("fit", "--json", "--provider", "grok")
	var doc fitDoc
	if code != 0 || json.Unmarshal([]byte(out), &doc) != nil || doc.Source != "local" || len(doc.Rows) != 1 {
		t.Fatalf("json: %d %q", code, out)
	}
	r := doc.Rows[0]
	if r.N != 2 || r.PassRate != nil || r.BenchN != 2 || r.MedianMinutes == nil || *r.MedianMinutes != 2 {
		t.Errorf("row %+v", r)
	}
	if !strings.Contains(out, `"pass_rate":null`) {
		t.Errorf("pass_rate not null: %s", out)
	}
	// Filter by kind.
	_, out, _ = wyRun("fit", "--json", "--task-kind", "review")
	doc = fitDoc{}
	if json.Unmarshal([]byte(out), &doc) != nil || len(doc.Rows) != 1 || doc.Rows[0].Provider != "agy" {
		t.Errorf("kind filter: %q", out)
	}
	// The rate appears once min_samples is met.
	if err := os.WriteFile(filepath.Join(d.Config.Path, "config.toml"), []byte("[tasks]\nmin_samples = 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, out, _ = wyRun("fit", "--json", "--provider", "grok")
	doc = fitDoc{}
	if json.Unmarshal([]byte(out), &doc) != nil || len(doc.Rows) != 1 || doc.Rows[0].PassRate == nil || *doc.Rows[0].PassRate != 1 {
		t.Errorf("rate at min_samples: %q", out)
	}
}

func TestFitEmptyAndBadFlags(t *testing.T) {
	jobTest(t)
	code, out, _ := wyRun("fit")
	if code != 0 || !strings.Contains(out, "no jobs recorded") {
		t.Errorf("empty: %d %q", code, out)
	}
	for _, args := range [][]string{
		{"fit", "--task-kind", "poetry"},
		{"fit", "--provider", "nobody"},
		{"fit", "--window", "soon"},
		{"fit", "extra"},
	} {
		if c, _, _ := wyRun(args...); c != 2 {
			t.Errorf("%v: code %d", args, c)
		}
	}
	if c, o, _ := wyRun("fit", "--help"); c != 0 || !strings.Contains(o, "Facts only") {
		t.Errorf("help %d %q", c, o)
	}
}

func TestFitHub(t *testing.T) {
	jobTest(t)
	old := fitHub
	t.Cleanup(func() { fitHub = old })
	var got url.Values
	fitHub = func(_ context.Context, _ config.Config, _ string, q url.Values) (jobs.Measurement, error) {
		got = q
		rate := 0.75
		return jobs.Measurement{Window: "30d", MinSamples: 3, Groups: []jobs.Group{
			{Provider: "grok", Model: "g1", TaskKind: "bounded-fix", N: 4, PassRate: &rate, LaneN: 1, BenchN: 3},
			{Provider: "agy", Model: "a1", TaskKind: "review", N: 1},
		}}, nil
	}
	code, out, errs := wyRun("fit", "--hub", "--json", "--provider", "grok", "--task-kind", "bounded-fix", "--window", "7d")
	var doc fitDoc
	if code != 0 || json.Unmarshal([]byte(out), &doc) != nil || doc.Source != "hub" || len(doc.Rows) != 1 {
		t.Fatalf("hub: %d %q %q", code, out, errs)
	}
	if doc.Rows[0].PassRate == nil || *doc.Rows[0].PassRate != 0.75 || doc.Rows[0].LaneN != 1 || doc.Rows[0].BenchN != 3 {
		t.Errorf("row %+v", doc.Rows[0])
	}
	if got.Get("provider") != "grok" || got.Get("task_kind") != "bounded-fix" || got.Get("window") != "7d" {
		t.Errorf("query %v", got)
	}
	// With no hub set, the real seam refuses with exit 4.
	fitHub = old
	if c, _, e := wyRun("fit", "--hub"); c != 4 || !strings.Contains(e, "hub") {
		t.Errorf("no hub: %d %q", c, e)
	}
}
