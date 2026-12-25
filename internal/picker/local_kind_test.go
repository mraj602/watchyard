package picker

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/record"
)

// A hook event is read by its own kind, also when its first bytes name another record's: here
// the payload of a tool call that has one.
func TestReadOutboxKindInsideAPayload(t *testing.T) {
	dir := t.TempDir()
	line := `{"v":1,"id":"hook-0000000000000000","kind":"hook_event","ts":"2026-12-01T10:00:00Z","machine":"m","payload":{"tool_input":{"kind":"token_rows","rows":"x"},"session_id":"s","hook_event_name":"Stop"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "2026-12-01.jsonl"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	n := 0
	o, err := ReadOutboxEach(dir, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), true, func(r *record.Record, _ time.Time) {
		if r.Kind == record.KindHookEvent && len(r.Payload) > 0 {
			n++
		}
	})
	if _, ok := o.Sessions["s"]; err != nil || !ok || n != 1 {
		t.Fatalf("sessions %v, %d records given, %v", o.Sessions, n, err)
	}
}
