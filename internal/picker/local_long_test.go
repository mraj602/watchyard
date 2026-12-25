package picker

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A damaged line longer than any record does not hide what follows it in the file, as
// wy status already has it.
func TestReadOutboxSkipsAnOverlongLine(t *testing.T) {
	dir := t.TempDir()
	line := func(sid string) string {
		return `{"v":1,"id":"` + sid + `-0000000000000000","kind":"hook_event","ts":"2026-12-01T10:00:00Z","machine":"m","payload":{"session_id":"` + sid + `","hook_event_name":"Stop"}}` + "\n"
	}
	data := []byte(line("before"))
	data = append(data, bytes.Repeat([]byte{0}, 3<<20)...)
	data = append(data, '\n')
	data = append(data, line("after")...)
	data = append(data, `{"v":1,"id":"torn-000000000000000","kind":"hook_event"`...)
	if err := os.WriteFile(filepath.Join(dir, "2026-12-01.jsonl"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	o, err := ReadOutbox(dir, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, sid := range []string{"before", "after"} {
		if _, ok := o.Sessions[sid]; !ok {
			t.Errorf("session %q was not read", sid)
		}
	}
	if len(o.Sessions) != 2 {
		t.Errorf("sessions: %v", o.Sessions)
	}
}
