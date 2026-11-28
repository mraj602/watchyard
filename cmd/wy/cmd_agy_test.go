package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mraj602/watchyard/internal/jobs"
)

// fakeAgyRun is a fake agy that answers /model and /usage from the fixtures (the second
// /usage reports one more percent of the Gemini 5-hour bucket used) and a headless run with
// run.json plus a response. It logs each run's arguments and working folder to <dir>/log.
func fakeAgyRun(t *testing.T, status string) (bin, log string) {
	t.Helper()
	td, err := filepath.Abs("../../internal/agycli/testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	log = filepath.Join(dir, "log")
	body := `#!/bin/sh
case "$*" in
"-p /model --output-format json") cat ` + td + `/model.json; exit 0 ;;
"-p /usage --output-format json")
  if [ -f ` + dir + `/usage-seen ]; then sed 's/"remaining_fraction":0.99892/"remaining_fraction":0.98892/' ` + td + `/usage.json
  else touch ` + dir + `/usage-seen; cat ` + td + `/usage.json; fi
  exit 0 ;;
"remote-control "*) echo "rc:$HOME:$*" >> ` + log + `; echo "Instance: box-1"; exit 0 ;;
"-p "*) pwd >> ` + log + `; echo "home:$HOME" >> ` + log + `; for a in "$@"; do echo "arg:$a" >> ` + log + `; done
  echo '{"conversation_id":"conv-1","status":"` + status + `","duration_seconds":3.5,"num_turns":2,"response":"the answer","usage":{"input_tokens":100,"output_tokens":20,"thinking_tokens":5,"cache_read_tokens":40,"total_tokens":165}}'
  exit 0 ;;
esac
exit 9
`
	bin = filepath.Join(dir, "agy")
	if err := os.WriteFile(bin, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	old := agyLocate
	agyLocate = func(string) (string, error) { return bin, nil }
	ohome, home := grokHome, t.TempDir()
	grokHome = func() string { return home }
	t.Cleanup(func() { agyLocate, grokHome = old, ohome })
	return bin, log
}

func readLog(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAgyRunRecordsAJob(t *testing.T) {
	d, _ := jobTest(t)
	_, log := fakeAgyRun(t, "success")
	work := t.TempDir()
	code, out, errs := wyRun("agy", "run", "--dir", work, "--task-kind", "search", "fix", "the", "bug")
	if code != 0 || out != "the answer\n" {
		t.Fatalf("agy run: %d %q %q", code, out, errs)
	}
	if !strings.Contains(errs, "agy conversation conv-1 (2 turns, 165 tokens, about 1.00% of the 5-hour quota)") ||
		!strings.Contains(errs, "wy job ") {
		t.Fatalf("stderr %q", errs)
	}
	l := readLog(t, log)
	for _, want := range []string{work + "\n", "arg:-p\narg:fix the bug\narg:--output-format\narg:json\n", "arg:--remote-control\n"} {
		if !strings.Contains(l, want) {
			t.Fatalf("agy got %q, want %q in it", l, want)
		}
	}
	// No --model/--effort given: agy runs on its own current model, which is recorded.
	if strings.Contains(l, "arg:--model") || strings.Contains(l, "arg:--dangerously-skip-permissions") {
		t.Fatalf("unexpected flags: %q", l)
	}
	rs, err := jobs.Open(d.State.Path).List()
	if err != nil || len(rs) != 1 {
		t.Fatalf("records %v %v", rs, err)
	}
	r := rs[0]
	if r.Provider != "agy" || r.Model != "gemini-4-hydrogen-high" || r.Effort != "high" || r.TaskKind != "search" ||
		r.TokensIn != 100 || r.TokensOut != 20 || r.TokensThinking != 5 || r.TokensCached != 40 ||
		r.DurationMS != 3500 || r.JobRef != "conv-1" || r.CostUSD != nil || r.QuotaPct == nil ||
		*r.QuotaPct != 1 || !r.QuotaEst {
		t.Fatalf("agy job %+v", r)
	}

	// --json carries the response, agy's run and the record; explicit flags reach agy.
	code, out, errs = wyRun("agy", "run", "--json", "--model", "claude-sonnet-4-6", "--effort", "low", "--yolo",
		"--resume", "conv-1", "--source", "bench", "--bench-task", "b-7", "go")
	var v struct {
		Response string `json:"response"`
		Run      struct {
			ConversationID string `json:"conversation_id"`
		} `json:"run"`
		Job *jobs.Outcome `json:"job"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &v) != nil || v.Response != "the answer" ||
		v.Run.ConversationID != "conv-1" || v.Job == nil || v.Job.Source != jobs.SourceBench ||
		v.Job.Model != "claude-sonnet-4-6" || v.Job.Effort != "low" || v.Job.BenchTask != "b-7" {
		t.Fatalf("--json: %d %s %s", code, out, errs)
	}
	// The Claude and GPT group's 5-hour bucket did not move in the fixtures.
	if v.Job.QuotaPct == nil || *v.Job.QuotaPct != 0 {
		t.Fatalf("other group's quota: %v", v.Job.QuotaPct)
	}
	l = readLog(t, log)
	for _, want := range []string{"arg:--model\narg:claude-sonnet-4-6\n", "arg:--effort\narg:low\n",
		"arg:--conversation\narg:conv-1\n", "arg:--dangerously-skip-permissions\n"} {
		if !strings.Contains(l, want) {
			t.Fatalf("agy got %q, want %q in it", l, want)
		}
	}
	if code, _, errs = wyRun("agy", "run", "--task-kind", "poetry", "x"); code != 2 || !strings.Contains(errs, "configured kinds") {
		t.Fatalf("unknown kind: %d %s", code, errs)
	}
	if code, _, _ = wyRun("agy", "run"); code != 2 {
		t.Fatal("no prompt")
	}
	if code, _, _ = wyRun("agy"); code != 2 {
		t.Fatal("bare agy")
	}
}

func TestAgyRunRemoteControlOptOut(t *testing.T) {
	d, _ := jobTest(t)
	_, log := fakeAgyRun(t, "success")
	if err := os.WriteFile(filepath.Join(d.Config.Path, "config.toml"), []byte("[providers.agy]\nremote_control = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := wyRun("agy", "run", "x"); code != 0 {
		t.Fatalf("agy run: %d %s", code, errs)
	}
	if l := readLog(t, log); strings.Contains(l, "--remote-control") || !strings.Contains(l, "arg:x\n") {
		t.Fatalf("remote_control = false still passed it: %q", l)
	}
}

func TestAgyRunFailsAfterRecording(t *testing.T) {
	d, _ := jobTest(t)
	fakeAgyRun(t, "error")
	if code, out, _ := wyRun("agy", "run", "x"); code != 1 || out != "the answer\n" {
		t.Fatalf("failed run: %d %q", code, out)
	}
	if rs, _ := jobs.Open(d.State.Path).List(); len(rs) != 1 {
		t.Fatalf("failed run not recorded: %v", rs)
	}
}

func TestAgyRunDisabledOrMissing(t *testing.T) {
	d, _ := jobTest(t)
	_, log := fakeAgyRun(t, "success")
	if err := os.WriteFile(filepath.Join(d.Config.Path, "config.toml"), []byte("[providers.agy]\nenabled = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := wyRun("agy", "run", "x"); code != 3 || !strings.Contains(errs, "turned off") {
		t.Fatalf("disabled: %d %s", code, errs)
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Fatal("a disabled agy was run")
	}
	if err := os.Remove(filepath.Join(d.Config.Path, "config.toml")); err != nil {
		t.Fatal(err)
	}
	agyLocate = func(string) (string, error) { return "", os.ErrNotExist }
	if code, _, _ := wyRun("agy", "run", "x"); code != 3 {
		t.Fatalf("missing agy: %d", code)
	}
}
