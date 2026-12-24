package ingest_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/record"
)

// A session's token totals are the same before and after a prune, as the reports are.
func TestSessionTotalsSurvivePrune(t *testing.T) {
	const id = "eeeeeeee-0000-4000-8000-000000000031"
	f := newFixture(t)
	m := "m_" + record.NewID(t0)
	d := f.device("laptop", m)
	f.now = t0
	other := row("msg_t3", id, t0.Add(-time.Minute), "~/x")
	other.Model = "claude-other"
	f.ingest(d, tokenRows(t, m, t0, []record.TokenRow{row("msg_t1", id, t0.Add(-48*time.Hour), "~/x"),
		row("msg_t2", id, t0.Add(-time.Minute), "~/x"), other}, id))
	ctx := context.Background()
	_, _, before, err := f.st.SessionTimeline(ctx, id)
	if err != nil || len(before) != 2 {
		t.Fatalf("totals %+v: %v", before, err)
	}
	res, err := f.st.Prune(ctx, t0.Add(-24*time.Hour), false)
	if err != nil || res.TokenRows != 1 {
		t.Fatalf("prune %+v: %v", res, err)
	}
	_, _, after, err := f.st.SessionTimeline(ctx, id)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("totals after a prune %+v, before %+v: %v", after, before, err)
	}
}
