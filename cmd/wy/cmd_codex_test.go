package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/paths"
	"github.com/mraj602/watchyard/internal/provider"
)

// fakeCodex points wy at the fake codex of internal/codexcli/testdata and returns the file
// it logs its calls to.
func fakeCodex(t *testing.T) string {
	t.Helper()
	bin, err := filepath.Abs("../../internal/codexcli/testdata/fake-codex")
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("FAKE_CODEX_LOG", log)
	t.Setenv("CODEX_HOME", "")
	old, oh, home := codexLocate, grokHome, t.TempDir()
	codexLocate = func(string) (string, error) { return bin, nil }
	grokHome = func() string { return home }
	t.Cleanup(func() { codexLocate, grokHome = old, oh })
	return log
}

func TestCodexRunRecordsAJob(t *testing.T) {
	d, _ := jobTest(t)
	log := fakeCodex(t)
	t.Setenv("FAKE_CODEX_STATE", t.TempDir())
	code, out, errs := wyRun("codex", "run", "--task-kind", "search", "--", "-fix", "the", "bug")
	if code != 0 || out != "the answer\n" {
		t.Fatalf("codex run: %d %q %q", code, out, errs)
	}
	if !strings.Contains(errs, "(1 turns, 125 tokens, about 3% of the 5-hour quota)") || !strings.Contains(errs, "wy job ") {
		t.Fatalf("stderr %q", errs)
	}
	// The prompt goes on stdin; the sandbox is pinned to read-only and no other flag is added.
	l := readLog(t, log)
	for _, want := range []string{"arg:exec\narg:--sandbox\narg:read-only\narg:--json\narg:-\nstdin:-fix the bug\n"} {
		if !strings.Contains(l, want) {
			t.Fatalf("codex got %q, want %q in it", l, want)
		}
	}
	rs, err := jobs.Open(d.State.Path).List()
	if err != nil || len(rs) != 1 {
		t.Fatalf("records %v %v", rs, err)
	}
	r := rs[0]
	if r.Provider != "codex" || r.Account != "default" || r.Model != "" || r.TaskKind != "search" || r.TokensIn != 60 ||
		r.TokensCached != 40 || r.TokensOut != 25 || r.TokensThinking != 5 || r.CostUSD != nil ||
		r.QuotaPct == nil || *r.QuotaPct != 3 || !r.QuotaEst || r.JobRef != "0199a213-81c0-7800-8aa1-bbab2a035a53" {
		t.Fatalf("codex job %+v", r)
	}
}

// A resumed thread's usage can include turns already recorded, so its tokens are left
// unknown; --sandbox goes before `resume`.
func TestCodexRunResume(t *testing.T) {
	jobTest(t)
	log := fakeCodex(t)
	code, out, errs := wyRun("codex", "run", "--json", "--model", "model-a", "--effort", "high", "--sandbox",
		"workspace-write", "--resume", "th-1", "--skip-git-repo-check", "--yolo", "--source", "bench", "--bench-task", "b-7", "go")
	var v struct {
		Response string        `json:"response"`
		Job      *jobs.Outcome `json:"job"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &v) != nil || v.Response != "the answer" || v.Job == nil {
		t.Fatalf("--json: %d %s %s", code, out, errs)
	}
	if v.Job.TokensIn != 0 || v.Job.TokensOut != 0 || v.Job.TokensCached != 0 || v.Job.Model != "model-a" || v.Job.Effort != "high" {
		t.Fatalf("job %+v", v.Job)
	}
	want := "arg:exec\narg:--sandbox\narg:workspace-write\narg:resume\narg:--json\narg:--model\narg:model-a\narg:--effort\narg:high\n" +
		"arg:--skip-git-repo-check\narg:--dangerously-bypass-approvals-and-sandbox\narg:th-1\narg:-\n"
	if l := readLog(t, log); !strings.Contains(l, want) {
		t.Fatalf("codex got %q, want %q", l, want)
	}
}

// Left to itself codex takes config.toml's sandbox, workspace-write in a project it trusts,
// or the resumed thread's saved one: wy says read-only unless asked otherwise.
func TestCodexRunArgsSandbox(t *testing.T) {
	for _, c := range []struct {
		o    codexRunOptions
		want string
	}{
		{codexRunOptions{}, "exec --sandbox read-only --json -"},
		{codexRunOptions{resume: "th-1"}, "exec --sandbox read-only resume --json th-1 -"},
		{codexRunOptions{sandbox: "workspace-write"}, "exec --sandbox workspace-write --json -"},
		{codexRunOptions{yolo: true}, "exec --json --dangerously-bypass-approvals-and-sandbox -"},
	} {
		if got := strings.Join(codexRunArgs(c.o), " "); got != c.want {
			t.Errorf("%+v: %q, want %q", c.o, got, c.want)
		}
	}
}

// A timeout asks codex to stop (SIGTERM, which its launcher passes on) before killing it.
func TestCodexRunTimeoutTerminates(t *testing.T) {
	jobTest(t)
	log := fakeCodex(t)
	t.Setenv("FAKE_CODEX_HANG", "1")
	code, _, errs := wyRun("codex", "run", "--timeout", "2s", "x")
	if code != 1 || !strings.Contains(errs, "timed out") {
		t.Fatalf("timeout: %d %q", code, errs)
	}
	if l := readLog(t, log); !strings.Contains(l, "exec got SIGTERM") {
		t.Fatalf("codex was not asked to stop: %q", l)
	}
}

func TestCodexRunFailures(t *testing.T) {
	d, _ := jobTest(t)
	fakeCodex(t)
	t.Setenv("FAKE_CODEX_EXEC", "exec-failed.jsonl")
	code, _, errs := wyRun("codex", "run", "x")
	if code != 1 || !strings.Contains(errs, "usage limit reached") {
		t.Fatalf("failed turn: %d %q", code, errs)
	}
	if rs, _ := jobs.Open(d.State.Path).List(); len(rs) != 1 {
		t.Fatalf("a failed turn is still a job: %v", rs)
	}
	for _, args := range [][]string{{"codex", "run", "--sandbox", "none", "x"}, {"codex", "run", "--resume", "--last", "x"},
		{"codex", "run", "--account", "nope", "x"}, {"codex", "run"}} {
		if code, _, errs := wyRun(args...); code != 2 {
			t.Fatalf("%v: %d %q", args, code, errs)
		}
	}
	codexLocate = func(string) (string, error) { return "", os.ErrNotExist }
	if code, _, _ := wyRun("codex", "run", "x"); code != 3 {
		t.Fatalf("no codex: %d", code)
	}
}

func TestCodexAccountAdd(t *testing.T) {
	jobTest(t)
	fakeCodex(t)
	old := providerDirs
	providerDirs = jobDirs
	t.Cleanup(func() { providerDirs = old })
	code, out, errs := wyRun("codex", "account", "add", "work")
	dir := filepath.Join(grokHome(), ".codex-work")
	if code != 0 || !strings.Contains(out, "CODEX_HOME="+dir+" codex login") {
		t.Fatalf("add: %d %q %q", code, out, errs)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Fatalf("folder: %v", err)
	}
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("FAKE_CODEX_LOG", log)
	if code, _, errs := wyRun("codex", "run", "--account", "work", "x"); code != 0 {
		t.Fatalf("run: %d %s", code, errs)
	}
	if l := readLog(t, log); !strings.Contains(l, "call:exec --sandbox read-only --json - home:"+dir) {
		t.Fatalf("calls %q", l)
	}
}

// The offer lists a codex account with its plan limits, caps it like any provider account and
// prints the codex run command.
func TestAccountNextOffersCodex(t *testing.T) {
	f := offerFixture(t)
	reset := nextNow.Add(2 * time.Hour)
	prev := offerReports
	t.Cleanup(func() { offerReports = prev })
	used := 65.0
	offerReports = func(context.Context, config.Config, paths.Dirs, string) []provider.Report {
		return []provider.Report{{ID: provider.Codex, Enabled: true, Installed: true,
			Accounts: []provider.AccountReport{{Account: provider.Account{Provider: provider.Codex, Key: "default", Label: "codex", SignedIn: true},
				Reading: &provider.Reading{Known: true, Windows: []provider.Window{
					{Key: "codex.5h", Span: "5h", UsedPct: fp(used), ResetsAt: &reset},
					{Key: "codex.weekly", Span: "weekly", UsedPct: fp(10)}}}}},
			Models: []provider.Model{{ID: "model-a", Default: true}}}}
	}
	r := f.run("--no-reserve", "--provider", "codex")
	for _, want := range []string{"codex/codex  signed in", "limit 5h: 35% left", "model-a (default)",
		"run: wy codex run --account default --model <id>"} {
		if r.code != 0 || !strings.Contains(r.out, want) {
			t.Fatalf("code %d, lacks %q:\n%s%s", r.code, want, r.out, r.errOut)
		}
	}
	// Protected: capped at 60% of the 5-hour window.
	f.set("next.accounts.codex.mode", "protected")
	if r = f.run("--no-reserve", "--provider", "codex"); !strings.Contains(r.out, "not usable now: at or projected over its cap") {
		t.Fatalf("protected: %s%s", r.out, r.errOut)
	}
}
