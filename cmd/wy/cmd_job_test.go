package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/paths"
)

// jobTest points the job commands at temp folders and a fake environment.
func jobTest(t *testing.T) (paths.Dirs, map[string]string) {
	t.Helper()
	d := testDirs(t)
	env := map[string]string{}
	od, og := jobDirs, jobGetenv
	jobDirs = func() (paths.Dirs, error) { return d, nil }
	jobGetenv = func(k string) string { return env[k] }
	t.Cleanup(func() { jobDirs, jobGetenv = od, og })
	return d, env
}

func wyRun(args ...string) (int, string, string) {
	var o, e bytes.Buffer
	code := dispatch(args, &o, &e)
	return code, o.String(), e.String()
}

func TestJobCLIRoundTrip(t *testing.T) {
	d, _ := jobTest(t)
	code, out, errs := wyRun("job", "record", "--provider", "claude", "--model", "claude-opus-4-7",
		"--task-kind", "db", "--tokens-in", "1200", "--tokens-out", "300", "--cost-usd", "0.42",
		"--duration", "95s", "--job-ref", "PR-12")
	id := strings.TrimSpace(out)
	if code != 0 || !jobs.IDRe.MatchString(id) {
		t.Fatalf("record: %d %q %s", code, out, errs)
	}
	// Unknown task kinds are refused, naming the configured ones.
	code, _, errs = wyRun("job", "record", "--provider", "grok", "--task-kind", "poetry")
	if code != 2 || !strings.Contains(errs, `unknown task kind "poetry"`) || !strings.Contains(errs, "camera, db, search") {
		t.Fatalf("unknown kind: %d %s", code, errs)
	}
	if code, _, _ = wyRun("job", "record", "--model", "x"); code != 2 {
		t.Fatalf("record without --provider: %d", code)
	}
	if code, _, _ = wyRun("job", "verdict", id, "pass", "--by", "test"); code != 0 {
		t.Fatal("verdict test")
	}
	code, out, _ = wyRun("job", "verdict", id, "pass", "--by", "reviewer:alice", "--json")
	var rec jobs.Outcome
	if code != 0 || json.Unmarshal([]byte(out), &rec) != nil || rec.Verdict != jobs.Pass || len(rec.Verdicts) != 2 {
		t.Fatalf("verdict reviewer: %d %s", code, out)
	}
	code, out, _ = wyRun("job", "verdict", id, "--override", "fail")
	if code != 0 || !strings.Contains(out, id+" fail") || !strings.Contains(out, "owner fail") {
		t.Fatalf("override: %d %s", code, out)
	}
	for _, bad := range [][]string{
		{"verdict", id, "--override", "partial"},     // the owner says pass or fail
		{"verdict", id, "pass", "--by", "owner"},     // owner only through --override
		{"verdict", id, "maybe", "--by", "test"},     // not a verdict
		{"verdict", id, "pass"},                      // no --by
		{"verdict", id, "pass", "--by", "reviewer:"}, // no handle
		{"verdict", id, "pass", "--by", "test", "--override", "fail"},
	} {
		if code, _, _ := wyRun(append([]string{"job"}, bad...)...); code != 2 {
			t.Fatalf("%v: exit %d, want 2", bad, code)
		}
	}
	if code, _, _ = wyRun("job", "verdict", "missing-job-1", "pass", "--by", "test"); code != 1 {
		t.Fatalf("verdict on a missing job: %d", code)
	}

	code, out, _ = wyRun("job", "list", "--json")
	var l []jobs.Outcome
	if code != 0 || json.Unmarshal([]byte(out), &l) != nil || len(l) != 1 {
		t.Fatalf("list: %d %s", code, out)
	}
	r := l[0]
	if r.RecordID != id || r.Provider != "claude" || r.TaskKind != "db" || r.TokensIn != 1200 || r.CostUSD == nil ||
		*r.CostUSD != 0.42 || r.DurationMS != 95000 || r.Verdict != jobs.Fail || len(r.Verdicts) != 3 ||
		r.Machine == "" || r.JobRef != "PR-12" || r.Source != jobs.SourceLane {
		t.Fatalf("listed %+v", r)
	}
	if code, out, _ = wyRun("job", "list"); code != 0 || !strings.Contains(out, id) || !strings.Contains(out, "claude/claude-opus-4-7") {
		t.Fatalf("list text: %s", out)
	}
	// The store is the state folder's jobs/outcomes.jsonl: 1 record + 3 verdict lines.
	b, err := os.ReadFile(filepath.Join(d.State.Path, "jobs", "outcomes.jsonl"))
	if err != nil || strings.Count(string(b), "\n") != 4 {
		t.Fatalf("store: %v\n%s", err, b)
	}

	code, out, _ = wyRun("job", "measure", "--json", "--min-samples", "1")
	var m jobs.Measurement
	if code != 0 || json.Unmarshal([]byte(out), &m) != nil || m.Window != "30d" || m.MinSamples != 1 || len(m.Groups) != 1 {
		t.Fatalf("measure: %d %s", code, out)
	}
	if g := m.Groups[0]; g.N != 1 || g.Fail != 1 || g.PassRate == nil || *g.PassRate != 0 || *g.MedianCostUSD != 0.42 {
		t.Fatalf("group %+v", g)
	}
	if code, out, _ = wyRun("job", "measure"); code != 0 || !strings.Contains(out, "claude/claude-opus-4-7") {
		t.Fatalf("measure text: %s", out)
	}
	if code, _, _ = wyRun("job", "measure", "--window", "soon"); code != 2 {
		t.Fatalf("bad window: %d", code)
	}
	code, out, _ = wyRun("job", "facts", "--json")
	if code != 0 || !strings.Contains(out, `"provider":"grok"`) || !strings.Contains(out, `"from":"defaults"`) {
		t.Fatalf("facts: %d %s", code, out)
	}
	if code, out, _ = wyRun("job", "facts"); code != 0 || !strings.Contains(out, "claude/") {
		t.Fatalf("facts text: %s", out)
	}
	if code, _, _ = wyRun("job"); code != 2 {
		t.Fatal("bare job")
	}
	if code, _, _ = wyRun("job", "bogus"); code != 2 {
		t.Fatal("bogus subcommand")
	}
}

func TestJobKindsFromConfig(t *testing.T) {
	d, _ := jobTest(t)
	if err := os.WriteFile(filepath.Join(d.Config.Path, "config.toml"), []byte("[tasks]\nkinds = [\"poetry\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := wyRun("job", "record", "--provider", "agy", "--task-kind", "poetry"); code != 0 {
		t.Fatalf("configured kind refused: %s", errs)
	}
	if code, _, errs := wyRun("job", "record", "--provider", "agy", "--task-kind", "db"); code != 2 ||
		!strings.Contains(errs, "configured kinds: poetry") {
		t.Fatalf("unconfigured kind: %d %s", code, errs)
	}
}

const grokUsageJSON = `{"sessionId":"s1","session":{"inputTokens":1000,"outputTokens":200,"cachedReadTokens":50,"totalTokens":1250,"modelCalls":2,"costUsdTicks":25000000,"turnCount":1,"primaryModelId":"grok-4.7"}}`

func TestGrokRunRecordsAJob(t *testing.T) {
	d, env := jobTest(t)
	fakeGrok(t, `if [ "$1" = usage ]; then echo '`+grokUsageJSON+`'; exit 0; fi
echo '{"text":"hello from grok","sessionId":"s1","num_turns":1,"total_cost_usd":0.5,"usage":{"total_tokens":1250}}'`)
	store := filepath.Join(d.State.Path, "jobs", "outcomes.jsonl")

	// Without --task-kind or $WY_JOB_ID: output exactly as before, nothing recorded.
	code, out, errs := runGrokCmd("run", "say", "hi")
	if code != 0 || out != "hello from grok\n" || !strings.HasPrefix(errs, "grok session s1 (") || strings.Contains(errs, "wy job") {
		t.Fatalf("plain run: %d %q %q", code, out, errs)
	}
	code, out, _ = runGrokCmd("run", "--json", "x")
	if code != 0 || strings.Contains(out, "job_id") {
		t.Fatalf("plain --json: %s", out)
	}
	if _, err := os.Stat(store); !os.IsNotExist(err) {
		t.Fatalf("a plain run recorded a job: %v", err)
	}
	if code, _, errs = runGrokCmd("run", "--task-kind", "poetry", "x"); code != 2 || !strings.Contains(errs, "configured kinds") {
		t.Fatalf("unknown kind: %d %s", code, errs)
	}

	code, out, errs = runGrokCmd("run", "--task-kind", "db", "--model", "grok-4.7", "x")
	if code != 0 || out != "hello from grok\n" || !strings.Contains(errs, "wy job ") {
		t.Fatalf("recorded run: %d %q %q", code, out, errs)
	}
	code, out, _ = runGrokCmd("run", "--task-kind", "bounded-fix", "--source", "bench", "--bench-task", "b-1", "--json", "x")
	var jo struct {
		Text  string `json:"text"`
		JobID string `json:"job_id"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &jo) != nil || jo.Text != "hello from grok" || !jobs.IDRe.MatchString(jo.JobID) {
		t.Fatalf("--json with a job: %s", out)
	}
	l, err := jobs.Open(d.State.Path).List()
	if err != nil || len(l) != 2 {
		t.Fatalf("records: %v %v", l, err)
	}
	r := l[0]
	if r.Provider != "grok" || r.Model != "grok-4.7" || r.TaskKind != "db" || r.TokensIn != 1000 || r.TokensOut != 200 ||
		r.TokensCached != 50 || r.CostUSD == nil || *r.CostUSD != 0.0025 || r.QuotaPct != nil || r.JobRef != "s1" {
		t.Fatalf("grok job %+v", r)
	}
	if b := l[1]; b.Source != jobs.SourceBench || b.BenchTask != "b-1" || b.Model != "grok-4.7" {
		t.Fatalf("bench job %+v", b)
	}

	// $WY_JOB_ID: the first run creates the record under that id, the next adds to it.
	env["WY_JOB_ID"] = "lane-job-0001"
	for i := 0; i < 2; i++ {
		if code, _, errs = runGrokCmd("run", "x"); code != 0 {
			t.Fatal(errs)
		}
	}
	j, err := jobs.Open(d.State.Path).Get("lane-job-0001")
	if err != nil || j.TokensIn != 2000 || *j.CostUSD != 0.005 || j.TaskKind != "" {
		t.Fatalf("WY_JOB_ID job %+v %v", j, err)
	}
	// A claude job handing work to grok gets a grok record that refers to it.
	if _, err := jobs.Open(d.State.Path).Record(jobs.Outcome{RecordID: "claude-job-0001", Provider: "claude", Source: jobs.SourceLane}); err != nil {
		t.Fatal(err)
	}
	env["WY_JOB_ID"] = "claude-job-0001"
	if code, _, errs = runGrokCmd("run", "--task-kind", "review", "x"); code != 0 {
		t.Fatal(errs)
	}
	l, _ = jobs.Open(d.State.Path).List()
	found := false
	for _, x := range l {
		if x.Provider == "grok" && x.JobRef == "claude-job-0001" && x.TaskKind == "review" {
			found = true
		}
	}
	if c, _ := jobs.Open(d.State.Path).Get("claude-job-0001"); !found || c.TokensIn != 0 {
		t.Fatalf("hand-off records: %+v", l)
	}
}
