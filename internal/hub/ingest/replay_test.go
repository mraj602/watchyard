package ingest_test

import (
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/hub/ingest"
	"github.com/mraj602/watchyard/internal/hub/store"
	"github.com/mraj602/watchyard/internal/provider"
	"github.com/mraj602/watchyard/internal/record"
)

// Records an older hub only stored are typed once after the upgrade; a switch notice is
// left alone, and an old record does not undo what a newer one set.
func TestTypeStoredRecords(t *testing.T) {
	f := newFixture(t)
	m := "m_" + record.NewID(t0)
	d := f.device("laptop", m)
	var changes []ingest.Changes
	seat := record.ProviderSeat("agy", "u0123456789abcdef")
	usage := func(at time.Time, label string) *record.Record {
		return usageRec(t, m, at, seat, record.ProviderUsagePayload{Provider: "agy", Account: "default", Label: label,
			Reading: &provider.Reading{Known: true, Source: "cache", At: at}})
	}
	move, err := record.NewSwitchMove(record.Meta{Machine: m, Client: "wy/0.6.0", Now: t0}, record.SwitchMovePayload{
		At: t0.Format(time.RFC3339), SessionID: "s1", Kind: "tmux", From: "a", To: "b"})
	if err != nil {
		t.Fatal(err)
	}
	notice, err := record.NewSwitchNotice(record.Meta{Machine: m, Client: "wy/0.6.0", Now: t0}, record.SwitchNoticePayload{
		Trigger: "switch_digest", Episode: "e1", Text: "moved", SinceAt: t0.Format(time.RFC3339)})
	if err != nil {
		t.Fatal(err)
	}
	f.now = t0
	old := usage(t0.Add(-time.Hour), "old")
	f.ingest(d, old, move, notice)
	// As an older hub left them: stored, nothing typed.
	if err := f.st.Write(f.ctx, func(tx *store.Tx) error {
		for _, q := range []string{`UPDATE record SET typed = 0, type_error = NULL`, `DELETE FROM switch_move`,
			`UPDATE seat SET reading_at = NULL, reading_json = NULL, label = NULL`} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.ingest(d, usage(t0, "new")) // the upgraded hub types a newer one before the replay
	f.ing.OnChange = func(c ingest.Changes) { changes = append(changes, c) }

	var cur ingest.TypeCursor
	steps := 0
	for done := false; !done; steps++ {
		if done, err = ingest.TypeStoredStep(f.ctx, f.st, &cur, 1); err != nil {
			t.Fatal(err)
		}
	}
	if cur.Typed != 2 || steps < 3 || len(changes) != 0 {
		t.Fatalf("typed %d in %d steps, changes %+v", cur.Typed, steps, changes)
	}
	if n := f.count(`SELECT count(*) FROM switch_move`); n != 1 {
		t.Fatalf("%d switch moves", n)
	}
	if n := f.count(`SELECT count(*) FROM seat WHERE label = 'new' AND reading_at = (SELECT max(ts) FROM record)`); n != 1 {
		t.Fatal("the old reading's label or time replaced the newer one")
	}
	if n := f.count(`SELECT count(*) FROM record WHERE typed = 0 AND kind = 'switch_notice'`); n != 1 {
		t.Fatalf("the notice: %d untyped", n)
	}
	// Once done, nothing is looked at again.
	if err := f.st.Write(f.ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE record SET typed = 0`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	again := ingest.TypeCursor{}
	if done, err := ingest.TypeStoredStep(f.ctx, f.st, &again, 100); err != nil || !done || again.Typed != 0 {
		t.Fatalf("second run: %v %v %+v", done, err, again)
	}
}
