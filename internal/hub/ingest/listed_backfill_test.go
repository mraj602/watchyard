package ingest_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/hub/ingest"
	"github.com/mraj602/watchyard/internal/hub/store"
	"github.com/mraj602/watchyard/internal/record"
)

// The backfill of session_listed is stopped half way by a restart, while lists older and newer
// than its mark arrive and a prune removes some: every list left ends up in it once.
func TestListedBackfillInterrupted(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hub.db")
	open := func() *store.Store {
		t.Helper()
		st, err := store.Open(ctx, path, store.Options{NoBackupBeforeMigrate: true})
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	st := open()
	defer func() { st.Close() }()
	m := "m_" + record.NewID(t0)
	dev := store.Device{ID: "dev_1", Kind: "machine", Name: "laptop", MachineID: m, Scopes: []string{"write"}}
	write := func(fn func(tx *store.Tx) error) {
		t.Helper()
		if err := st.Write(ctx, fn); err != nil {
			t.Fatal(err)
		}
	}
	write(func(tx *store.Tx) error {
		if _, err := tx.EnsureMachine(m, "laptop", t0.UnixMilli()); err != nil {
			return err
		}
		return tx.InsertDevice(dev, make([]byte, 32))
	})
	const id = "eeeeeeee-0000-4000-8000-000000000051"
	send := func(at time.Time) {
		t.Helper()
		g := &ingest.Ingester{Store: st, Now: func() time.Time { return t0.Add(24 * time.Hour) }}
		rep, err := g.Ingest(ctx, dev, body(t, sessionList(t, m, at, map[string]any{"sessionId": id, "status": "busy"})), nil)
		if err != nil || len(rep.Rejected) > 0 {
			t.Fatalf("%+v %v", rep, err)
		}
	}
	for i := range 10 {
		send(t0.Add(time.Duration(i) * time.Minute))
	}
	// As a hub that ran the old binary left them.
	write(func(tx *store.Tx) error {
		if _, err := tx.Exec(`DELETE FROM session_listed`); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE session_listed_state SET done = 0`)
		return err
	})
	step := func() bool {
		t.Helper()
		done, err := ingest.ListedStep(ctx, st, 4)
		if err != nil {
			t.Fatal(err)
		}
		return done
	}
	if step() {
		t.Fatal("done after 4 of 10 lists")
	}
	send(t0.Add(30 * time.Second)) // before the mark
	send(t0.Add(time.Hour))        // after it
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st = open()
	if _, err := st.Prune(ctx, t0.Add(4*time.Minute), false); err != nil { // the mark's own list goes too
		t.Fatal(err)
	}
	for n := 0; !step(); n++ {
		if n > 5 {
			t.Fatal("the backfill does not end")
		}
	}
	for q, want := range map[string]int{
		`SELECT count(*) FROM record WHERE kind = 'session_list'`:             7,
		`SELECT count(*) FROM session_listed WHERE session_id = '` + id + `'`: 7,
		`SELECT count(*) FROM session_listed WHERE session_id = ''`:           7,
	} {
		var n int
		if err := st.R().QueryRow(q).Scan(&n); err != nil || n != want {
			t.Errorf("%s = %d, want %d (%v)", q, n, want, err)
		}
	}
}
