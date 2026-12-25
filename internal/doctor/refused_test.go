package doctor

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// Records the hub refused are reported: a warning while the newest is recent, then OK.
func TestRefusedRecordsAreReported(t *testing.T) {
	e := newFakeHome(t, `{}`)
	rep := Run(context.Background(), e.opts(nil))
	for _, c := range rep.Checks {
		if c.Name == "refused records" {
			t.Fatalf("nothing was refused: %+v", c)
		}
	}
	file := filepath.Join(e.dirs.State.Path, "outbox", "rejected.jsonl")
	write(t, file, `{"id":"a","reason":"id_conflict","time":"2026-09-01T00:00:00.000Z","record":{}}`+"\n")
	c := wantLevel(t, Run(context.Background(), e.opts(nil)), "refused records", "", OK)
	if !strings.HasPrefix(c.Detail, "1, ") {
		t.Errorf("%q", c.Detail)
	}
	write(t, file, `{"id":"a","reason":"id_conflict","time":"2026-09-01T00:00:00.000Z","record":{}}`+"\n"+
		`{"id":"b","reason":"bad_envelope: \u001b[31mx","time":"2026-10-12T11:00:00.000Z","record":{}}`+"\n")
	c = wantLevel(t, Run(context.Background(), e.opts(nil)), "refused records", "", Warn)
	if !strings.HasPrefix(c.Detail, "2, ") || !strings.Contains(c.Detail, "bad_envelope:") || strings.Contains(c.Detail, "\x1b") {
		t.Errorf("%q", c.Detail)
	}
}
