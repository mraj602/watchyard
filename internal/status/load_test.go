package status

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Load decodes each record once, so a newer wy's unknown fields must still be ignored, not
// refused, in the envelope and in a session list.
func TestLoadNewerFields(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	line := `{"v":1,"id":"a","kind":"session_list","ts":"2026-01-02T03:04:05.000Z","machine":"m","slot":"~/.claude",` +
		`"seat":{"email":"x@example.com","later":1},"later":{"a":[1]},"payload":{"complete":true,"later":2,` +
		`"sessions":[{"sessionId":"s1","cwd":"/w","status":"busy","later":3}]}}` + "\n"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "2026-01-02.jsonl"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	recs, err := Load(dir, now.Add(-time.Hour))
	if err != nil || len(recs) != 1 {
		t.Fatalf("%d records, %v", len(recs), err)
	}
	s := Adapt(recs)["s1"]
	if s == nil || s.Cwd != "/w" || s.Slot != "~/.claude" || s.Seat == nil || s.Seat.Email != "x@example.com" {
		t.Fatalf("session: %+v", s)
	}
}
