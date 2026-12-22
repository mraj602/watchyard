package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/bench"
	"github.com/mraj602/watchyard/internal/grokcli"
	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/paths"
)

// benchSuite writes a suite with the named tasks. Each task is a fixture repo with a file
// answer.txt that the check script wants to read "42".
func benchSuite(t *testing.T, cap string, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	var list []string
	for _, n := range names {
		list = append(list, `"`+n+`"`)
		td := filepath.Join(dir, n)
		if err := os.MkdirAll(filepath.Join(td, "repo"), 0o755); err != nil {
			t.Fatal(err)
		}
		files := map[string]string{
			"task.toml":       "name = \"" + n + "\"\nkind = \"bounded-fix\"\nest_cost_usd = 0.10\ntimeout = \"1m\"\n",
			"prompt.md":       "make answer.txt say 42\n",
			"check.sh":        "#!/bin/sh\ngrep -qx 42 answer.txt && test -f \"$BENCH_TASK_DIR/prompt.md\"\n",
			"repo/answer.txt": "0\n",
		}
		for f, c := range files {
			mode := os.FileMode(0o644)
			if f == "check.sh" {
				mode = 0o755
			}
			if err := os.WriteFile(filepath.Join(td, f), []byte(c), mode); err != nil {
				t.Fatal(err)
			}
		}
	}
	body := "spend_cap_usd = " + cap + "\ntasks = [" + strings.Join(list, ", ") + "]\n"
	if err := os.WriteFile(filepath.Join(dir, "suite.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

type fakeBench struct {
	calls   []bench.Run
	dirs    []string
	solve   func(task string) bool
	cost    float64
	failRun bool
}

func (f *fakeBench) install(t *testing.T, d paths.Dirs) {
	old := benchRunner
	t.Cleanup(func() { benchRunner = old })
	benchRunner = func(_ context.Context, r bench.Run, tk bench.Task, dir string) (string, error) {
		f.calls = append(f.calls, r)
		f.dirs = append(f.dirs, dir)
		if f.solve == nil || f.solve(tk.Name) {
			if err := os.WriteFile(filepath.Join(dir, "answer.txt"), []byte("42\n"), 0o644); err != nil {
				return "", err
			}
		}
		if f.failRun {
			return "", os.ErrDeadlineExceeded
		}
		at := time.Now().UTC()
		c := f.cost
		o, err := jobs.Open(d.State.Path).Record(jobs.Outcome{RecordID: jobs.NewID(at), Provider: r.Provider,
			Model: r.Model, TaskKind: tk.Kind, Source: jobs.SourceBench, BenchTask: tk.Name, StartedAt: at, CostUSD: &c})
		return o.RecordID, err
	}
}

func TestBenchEmptySuite(t *testing.T) {
	jobTest(t)
	dir := benchSuite(t, "5.0")
	code, out, errs := wyRun("bench", "run", "--suite", dir, "--provider", "grok")
	if code != 0 || !strings.Contains(out, "no tasks") {
		t.Fatalf("empty: %d %q %q", code, out, errs)
	}
}

func TestBenchArgErrors(t *testing.T) {
	jobTest(t)
	dir := benchSuite(t, "5.0", "a")
	for _, args := range [][]string{
		{"bench"},
		{"bench", "go"},
		{"bench", "run", "--suite", dir},
		{"bench", "run", "--suite", dir, "--provider", "claude"},
		{"bench", "run", "--suite", dir, "--provider", "nobody"},
		{"bench", "run", "--suite", dir, "--model", "m", "--provider", "grok"},
		{"bench", "run", "--suite", filepath.Join(dir, "missing"), "--provider", "grok"},
	} {
		if code, _, errs := wyRun(args...); code != 2 {
			t.Errorf("%v: code %d err %q", args, code, errs)
		}
	}
	if code, out, _ := wyRun("bench", "run", "--help"); code != 0 || !strings.Contains(out, "never picked") {
		t.Errorf("help: %d %q", code, out)
	}
}

func TestBenchDryRunAndCap(t *testing.T) {
	d, _ := jobTest(t)
	f := &fakeBench{}
	f.install(t, d)
	dir := benchSuite(t, "5.0", "a", "b")
	code, out, errs := wyRun("bench", "run", "--suite", dir, "--provider", "grok", "--model", "m1", "--provider", "agy", "--dry-run")
	if code != 0 || len(f.calls) != 0 || !strings.Contains(out, "4 runs") || !strings.Contains(out, "$0.40") {
		t.Fatalf("dry: %d %q %q calls %d", code, out, errs, len(f.calls))
	}
	code, out, _ = wyRun("bench", "run", "--suite", dir, "--provider", "grok", "--dry-run", "--json")
	var doc benchDoc
	if code != 0 || json.Unmarshal([]byte(out), &doc) != nil || len(doc.Runs) != 2 || !doc.DryRun {
		t.Fatalf("dry json: %d %q", code, out)
	}
	// A plan over the cap is refused and nothing runs.
	small := benchSuite(t, "0.15", "a", "b")
	code, out, errs = wyRun("bench", "run", "--suite", small, "--provider", "grok")
	if code != 2 || len(f.calls) != 0 || !strings.Contains(out+errs, "spend cap") {
		t.Fatalf("cap: %d %q %q calls %d", code, out, errs, len(f.calls))
	}
}

func TestBenchRunsAndJudges(t *testing.T) {
	d, _ := jobTest(t)
	f := &fakeBench{cost: 0.05, solve: func(task string) bool { return task == "a" }}
	f.install(t, d)
	dir := benchSuite(t, "5.0", "a", "b")
	code, out, errs := wyRun("bench", "run", "--suite", dir, "--provider", "grok", "--model", "m1", "--json")
	if code != 0 {
		t.Fatalf("run: %d %q %q", code, out, errs)
	}
	var doc benchDoc
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Passed != 1 || doc.Failed != 1 || len(doc.Runs) != 2 || doc.SpentUSD < 0.0999 || doc.SpentUSD > 0.1001 {
		t.Fatalf("doc %+v", doc)
	}
	list, err := jobs.Open(d.State.Path).List()
	if err != nil || len(list) != 2 {
		t.Fatalf("jobs %v %v", list, err)
	}
	got := map[string]string{}
	for _, o := range list {
		if o.Source != jobs.SourceBench || o.TaskKind != "bounded-fix" || len(o.Verdicts) != 1 || o.Verdicts[0].By != jobs.ByTest {
			t.Errorf("job %+v", o)
		}
		got[o.BenchTask] = o.Verdict
	}
	if got["a"] != jobs.Pass || got["b"] != jobs.Fail {
		t.Errorf("verdicts %v", got)
	}
	// The suite's own repo is untouched, and the scratch copies are gone.
	if b, _ := os.ReadFile(filepath.Join(dir, "a", "repo", "answer.txt")); string(b) != "0\n" {
		t.Errorf("fixture changed: %q", b)
	}
	for _, s := range f.dirs {
		if strings.HasPrefix(s, dir) || !strings.HasPrefix(s, d.State.Path) {
			t.Errorf("scratch %q is not under the state folder", s)
		}
		if _, err := os.Stat(s); !os.IsNotExist(err) {
			t.Errorf("scratch %q left behind", s)
		}
	}
}

func TestBenchRunnerErrorAndSpendStop(t *testing.T) {
	d, _ := jobTest(t)
	f := &fakeBench{failRun: true}
	f.install(t, d)
	dir := benchSuite(t, "5.0", "a")
	code, out, _ := wyRun("bench", "run", "--suite", dir, "--provider", "agy", "--json")
	var doc benchDoc
	if code != 0 || json.Unmarshal([]byte(out), &doc) != nil || doc.Errored != 1 {
		t.Fatalf("error run: %d %q", code, out)
	}
	if l, _ := jobs.Open(d.State.Path).List(); len(l) != 0 {
		t.Errorf("a failed run with no job recorded one: %v", l)
	}

	// Actual cost counts: after the first run spends the cap, the next is skipped.
	f2 := &fakeBench{cost: 0.2}
	f2.install(t, d)
	cap := benchSuite(t, "0.25", "a", "b")
	code, out, _ = wyRun("bench", "run", "--suite", cap, "--provider", "grok", "--json")
	doc = benchDoc{}
	if code != 0 || json.Unmarshal([]byte(out), &doc) != nil || len(f2.calls) != 1 || doc.Skipped != 1 || doc.StoppedFor != "spend cap" {
		t.Fatalf("spend stop: %d calls %d %+v", code, len(f2.calls), doc)
	}
}

// A relative --suite (as the docs show it) judges the runs like an absolute one.
func TestBenchRelativeSuite(t *testing.T) {
	d, _ := jobTest(t)
	f := &fakeBench{cost: 0.05}
	f.install(t, d)
	dir := benchSuite(t, "5.0", "a")
	t.Chdir(filepath.Dir(dir))
	code, out, errs := wyRun("bench", "run", "--suite", filepath.Base(dir), "--provider", "grok")
	if code != 0 || !strings.Contains(out, "1 passed, 0 failed") {
		t.Fatalf("relative suite: %d %q %q", code, out, errs)
	}
}

// A prompt that starts with "-" (a Markdown list) is the prompt, not a flag of the run.
func TestBenchPromptWithDash(t *testing.T) {
	jobTest(t)
	old := grokLocate
	t.Cleanup(func() { grokLocate = old })
	grokLocate = func(string) (string, error) { return "", grokcli.ErrNotFound }
	_, err := benchRunner(context.Background(), bench.Run{Provider: "grok"},
		bench.Task{Name: "a", Kind: "bounded-fix", Timeout: time.Minute, PromptText: "- fix the bug"}, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), grokcli.ErrNotFound.Error()) {
		t.Fatalf("the prompt was read as a flag: %v", err)
	}
}
