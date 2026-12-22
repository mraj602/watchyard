package main

import (
	"context"
	"encoding/json"
	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/paths"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/jobs"
)

// adviceSeed records judged jobs for a provider and kind in the state folder of the fixture.
func adviceSeed(t *testing.T, f *nextFixture, provider, kind string, n int) {
	t.Helper()
	st := jobs.Open(f.dirs.State.Path)
	for i := 0; i < n; i++ {
		at := nextNow.Add(-time.Duration(i+1) * time.Hour)
		o, err := st.Record(jobs.Outcome{RecordID: jobs.NewID(at), Provider: provider,
			Model: "m1", TaskKind: kind, Source: jobs.SourceLane, StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		for _, by := range []string{jobs.ByTest, "reviewer:r1"} {
			if _, err := st.AddVerdict(o.RecordID, jobs.VerdictEntry{By: by, Verdict: jobs.Pass, At: nextNow.Add(-time.Minute)}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func adviceFixture(t *testing.T) *nextFixture {
	f := newNextFixture(t)
	f.seats = []map[string]any{
		seat("seat_1", "a1", "o1", "one@example.test", "claude-1", 95, 20),
		seat("seat_2", "a2", "o2", "two@example.test", "laptop-two", 10, 30),
	}
	f.set("next.strategy", "smart")
	return f
}

type adviceDoc struct {
	Advice *struct {
		TaskKind   string `json:"task_kind"`
		MinSamples int    `json:"min_samples"`
		Quality    string `json:"quality"`
		SortedBy   string `json:"sorted_by"`
		Options    []struct {
			Provider string   `json:"provider"`
			N        int      `json:"n"`
			PassRate *float64 `json:"pass_rate"`
			LaneN    int      `json:"lane_n"`
		} `json:"options"`
	} `json:"advice"`
}

func TestAccountNextAdviceShape(t *testing.T) {
	f := adviceFixture(t)
	adviceSeed(t, f, "grok", "bounded-fix", 2)
	f.set("tasks.min_samples", "5")
	r := f.run("--json", "--no-reserve", "--task-kind", "bounded-fix")
	if r.code != 0 {
		t.Fatalf("code %d err %q", r.code, r.errOut)
	}
	var d adviceDoc
	if err := json.Unmarshal([]byte(r.out), &d); err != nil || d.Advice == nil {
		t.Fatalf("no advice: %v %q", err, r.out)
	}
	a := d.Advice
	if a.TaskKind != "bounded-fix" || a.Quality != "unknown" || a.SortedBy == "" || a.MinSamples != 5 {
		t.Errorf("advice %+v", a)
	}
	var sawGrok bool
	prev := ""
	for _, o := range a.Options {
		if o.Provider < prev {
			t.Errorf("options not sorted by provider: %+v", a.Options)
		}
		prev = o.Provider
		if o.Provider == "grok" {
			sawGrok = true
			if o.N != 2 || o.LaneN != 2 || o.PassRate != nil {
				t.Errorf("grok row under min_samples: %+v", o)
			}
		}
	}
	if !sawGrok {
		t.Errorf("no grok row: %+v", a.Options)
	}
	if !strings.Contains(r.out, `"pass_rate": null`) && !strings.Contains(r.out, `"pass_rate":null`) {
		t.Errorf("pass_rate is not null: %s", r.out)
	}
}

func TestAccountNextAdviceFlagErrors(t *testing.T) {
	f := adviceFixture(t)
	if r := f.run("--no-reserve", "--task-kind", "nonsense"); r.code != 2 {
		t.Errorf("unknown kind: code %d err %q", r.code, r.errOut)
	}
	// --provider alone prints that provider's entry now; launching it still needs a kind.
	if r := f.run("--no-reserve", "--provider", "grok"); r.code != 0 {
		t.Errorf("--provider alone: code %d err %q", r.code, r.errOut)
	}
	if r := f.run("--no-reserve", "--provider", "grok", "--exec"); r.code != 2 {
		t.Errorf("--provider --exec without a kind: code %d err %q", r.code, r.errOut)
	}
	if r := f.run("--no-reserve", "--task-kind", "bounded-fix", "--provider", "nobody"); r.code != 2 {
		t.Errorf("unknown provider: code %d err %q", r.code, r.errOut)
	}
}

func TestAccountNextProviderExecNeedsMayLaunch(t *testing.T) {
	f := adviceFixture(t)
	called := 0
	old := nextLaunchers["grok"]
	t.Cleanup(func() { nextLaunchers["grok"] = old })
	var got []string
	nextLaunchers["grok"] = func(args []string, _, _ io.Writer) error {
		called++
		got = args
		return nil
	}
	r := f.run("--no-reserve", "--task-kind", "bounded-fix", "--provider", "grok", "--exec", "--", "fix the bug")
	if r.code != 2 || called != 0 || !strings.Contains(r.errOut, "next.may_launch") {
		t.Fatalf("refusal: code %d called %d err %q", r.code, called, r.errOut)
	}
	f.set("next.may_launch", "true")
	r = f.run("--no-reserve", "--task-kind", "bounded-fix", "--provider", "grok", "--exec", "--", "fix the bug")
	if r.code != 0 || called != 1 {
		t.Fatalf("launch: code %d called %d err %q", r.code, called, r.errOut)
	}
	if strings.Join(got, " ") != "--task-kind bounded-fix fix the bug" {
		t.Errorf("launcher args %q", got)
	}
	if r = f.run("--no-reserve", "--task-kind", "bounded-fix", "--provider", "grok", "--exec"); r.code != 2 {
		t.Errorf("no prompt: code %d", r.code)
	}
	// --exclude names Claude accounts: refused, not dropped, before anything is launched.
	r = f.run("--no-reserve", "--task-kind", "bounded-fix", "--provider", "grok", "--exclude", "claude", "--exec", "--", "fix the bug")
	if r.code != 2 || called != 1 || !strings.Contains(r.errOut, "--exclude") {
		t.Errorf("--exclude with a provider: code %d called %d err %q", r.code, called, r.errOut)
	}
}

func TestAccountNextClaudePickUnchangedByTaskKind(t *testing.T) {
	f := adviceFixture(t)
	plain := f.run("--no-reserve")
	with := f.run("--no-reserve", "--task-kind", "bounded-fix")
	if plain.code != with.code || !strings.HasPrefix(with.out, strings.TrimRight(plain.out, "\n")) {
		t.Fatalf("plain %d %q; with %d %q", plain.code, plain.out, with.code, with.out)
	}
	if !strings.Contains(with.out, "bounded-fix") {
		t.Errorf("no advice in text: %q", with.out)
	}
	pe := f.run("--env", "--task-kind", "bounded-fix")
	pp := f.run("--env")
	if pe.out != pp.out || pe.code != pp.code {
		t.Errorf("env differs: %q vs %q", pe.out, pp.out)
	}
}

// The advice never reads the real grok or agy: tests see no provider accounts unless they
// set adviceProviderFacts themselves.
func init() {
	adviceProviderFacts = func(context.Context, config.Config, paths.Dirs, string) adviceFacts { return adviceFacts{} }
}
