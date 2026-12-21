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
