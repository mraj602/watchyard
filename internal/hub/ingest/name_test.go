package ingest_test

import (
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/record"
)

// A hook event's derived.session_name names the session (record.md 4.1).
func TestHookDerivedSessionName(t *testing.T) {
	f := newFixture(t)
	d := f.device("R", rsMachine)
	r := rsHook(t, "~/.claude", rsSeat1, `{"session_id":"`+rsSID+`","hook_event_name":"SessionStart","source":"startup","cwd":"/home/a/assembly-orch"}`, t0)
	r.Derived = record.Derived{}
	r.Derived.Set("session_name", "asm-lane")
	rsIngest(t, f, d, r)
	if v := rsSession(t, f, t0.Add(time.Minute)); v.Name == nil || *v.Name != "asm-lane" {
		t.Fatalf("name = %v", v.Name)
	}
}
