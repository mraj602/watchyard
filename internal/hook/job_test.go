package hook

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/jobs"
)

func TestStopUpdatesTheJobDuration(t *testing.T) {
	sb := newSandbox(t)
	stop := []byte(`{"hook_event_name":"Stop","session_id":"s1"}`)
	// No WY_JOB_ID, or no job file: nothing is created.
	sb.run("Stop", stop)
	sb.env["WY_JOB_ID"] = "job-claude-1"
	sb.run("Stop", stop)
	if _, err := os.Stat(filepath.Join(sb.state(), "jobs")); !os.IsNotExist(err) {
		t.Fatalf("jobs folder created without a job: %v", err)
	}
	s := jobs.Open(sb.state())
	start := time.Now().Add(-90 * time.Second)
	if _, err := s.Record(jobs.Outcome{RecordID: "job-claude-1", Provider: "claude", Source: jobs.SourceLane, StartedAt: start}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Record(jobs.Outcome{RecordID: "job-grok-1", Provider: "grok", Source: jobs.SourceLane, StartedAt: start}); err != nil {
		t.Fatal(err)
	}
	sb.run("Stop", stop)
	sb.run("PreToolUse", []byte(`{"hook_event_name":"PreToolUse","session_id":"s1","tool_name":"Bash"}`))
	got, err := s.Get("job-claude-1")
	if err != nil || got.DurationMS < 89_000 || got.DurationMS > 600_000 {
		t.Fatalf("claude job after Stop: %+v %v (errors: %s)", got, err, sb.errorLog())
	}
	// Another provider's record is left alone.
	sb.env["WY_JOB_ID"] = "job-grok-1"
	sb.run("Stop", stop)
	if g, _ := s.Get("job-grok-1"); g.DurationMS != 0 {
		t.Fatalf("grok job changed: %+v", g)
	}
	if e := sb.errorLog(); e != "" {
		t.Fatalf("errors: %s", e)
	}
	if n := len(sb.ofKind("hook_event")); n != 5 {
		t.Fatalf("hook events: %d, want 5", n)
	}
}
