package ingest_test

import (
	"context"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/hub/ingest"
	"github.com/mraj602/watchyard/internal/record"
)

// A refold after pruning keeps the sessions whose records are gone.
func TestRefoldKeepsPrunedSessions(t *testing.T) {
	const id = "eeeeeeee-0000-4000-8000-000000000009"
	f := newFixture(t)
	m := "m_" + record.NewID(t0)
	d := f.device("laptop", m)
	f.now = t0
	f.ingest(d, tokenRows(t, m, t0, []record.TokenRow{row("msg_p", id, t0.Add(-time.Hour), "~/x")}, id))
	if _, err := f.st.Prune(context.Background(), t0.Add(time.Hour), false); err != nil {
		t.Fatal(err)
	}
	rep, err := ingest.Refold(context.Background(), f.st, false)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Changed != 0 || rep.Started != 0 {
		t.Fatalf("refold changed a pruned session: %+v", rep)
	}
}

// A refold after a prune keeps what only the pruned records said: the session's older
// transitions and, for a session known from its transcript, its start.
func TestRefoldKeepsPrunedPast(t *testing.T) {
	const live, hist = "eeeeeeee-0000-4000-8000-000000000021", "eeeeeeee-0000-4000-8000-000000000022"
	f := newFixture(t)
	m := "m_" + record.NewID(t0)
	d := f.device("laptop", m)
	old := t0.Add(-40 * 24 * time.Hour)
	ev := func(at time.Time, name string) *record.Record {
		return hook(t, m, at, `{"session_id":"`+live+`","cwd":"/w","hook_event_name":"`+name+`"}`)
	}
	f.now = old
	f.ingest(d, ev(old, "UserPromptSubmit"), ev(old.Add(time.Minute), "Stop"),
		tokenRows(t, m, old, []record.TokenRow{row("msg_h1", hist, old.Add(-time.Hour), "~/x")}, hist))
	f.now = t0
	f.ingest(d, ev(t0.Add(-time.Hour), "UserPromptSubmit"), ev(t0, "Stop"),
		tokenRows(t, m, t0, []record.TokenRow{row("msg_h2", hist, t0.Add(-time.Hour), "~/x")}, hist))
	if _, err := f.st.Prune(context.Background(), t0.Add(-30*24*time.Hour), false); err != nil {
		t.Fatal(err)
	}
	f.ingest(d, ev(t0.Add(-30*time.Minute), "PermissionRequest")) // late: refolds the session
	if n := f.count(`SELECT count(*) FROM session_transition WHERE session_id = '` + live + `'`); n != 5 {
		t.Errorf("%d transitions after the refold, want 5 (2 of them from before the prune)", n)
	}
	for range 2 {
		if _, err := ingest.Refold(context.Background(), f.st, false); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.count(`SELECT count(*) FROM session_transition WHERE session_id = '` + live + `'`); n != 5 {
		t.Errorf("%d transitions after wy hub refold, want 5", n)
	}
	if n := f.count(`SELECT started_at FROM session WHERE id = '` + hist + `'`); n != int(old.Add(-time.Hour).UnixMilli()) {
		t.Errorf("the history session's start moved to %s", time.UnixMilli(int64(n)))
	}
}

// Token rows sent again after a prune do not turn a session whose hook events are gone
// into an imported one.
func TestRefoldAfterPruneAndResendKeepsLiveSession(t *testing.T) {
	const id = "eeeeeeee-0000-4000-8000-000000000041"
	f := newFixture(t)
	m := "m_" + record.NewID(t0)
	d := f.device("laptop", m)
	old := t0.Add(-40 * 24 * time.Hour)
	f.now = old
	f.ingest(d, hook(t, m, old, `{"session_id":"`+id+`","cwd":"/w","hook_event_name":"UserPromptSubmit"}`),
		hook(t, m, old.Add(time.Minute), `{"session_id":"`+id+`","cwd":"/w","hook_event_name":"SessionEnd","reason":"logout"}`),
		tokenRows(t, m, old, []record.TokenRow{row("msg_r1", id, old, "~/x")}, id))
	if _, err := f.st.Prune(context.Background(), t0.Add(-30*24*time.Hour), false); err != nil {
		t.Fatal(err)
	}
	f.now = t0
	f.ingest(d, tokenRows(t, m, t0, []record.TokenRow{row("msg_r1", id, old, "~/x")}, id))
	rep, err := ingest.Refold(context.Background(), f.st, false)
	if err != nil {
		t.Fatal(err)
	}
	if v := f.session(id); rep.Changed != 0 || v.Detail == nil || *v.Detail != "logout" {
		t.Fatalf("refold changed a pruned session: %+v, detail %v", rep, v.Detail)
	}
}
