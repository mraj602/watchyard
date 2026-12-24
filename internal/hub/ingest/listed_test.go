package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/hub/store"
	"github.com/mraj602/watchyard/internal/record"
)

// A refold from session_listed gets the same inputs as one that reads the session_list
// records, whether the table was filled at ingest or afterwards, and a prune takes its rows.
func TestListedEqualsRecords(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "hub.db"), store.Options{NoBackupBeforeMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	t0 := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	m := "m_" + record.NewID(t0)
	dev := store.Device{ID: "dev_1", Kind: "machine", Name: "laptop", MachineID: m, Scopes: []string{"write"}}
	if err := st.Write(ctx, func(tx *store.Tx) error {
		if _, err := tx.EnsureMachine(m, "laptop", t0.UnixMilli()); err != nil {
			return err
		}
		return tx.InsertDevice(dev, make([]byte, 32))
	}); err != nil {
		t.Fatal(err)
	}
	now := t0.Add(100 * time.Hour)
	g := &Ingester{Store: st, Now: func() time.Time { return now }}
	rng := rand.New(rand.NewPCG(1, 2))
	ids := []string{"aaaaaaaa-0000-4000-8000-000000000001", "bbbbbbbb-0000-4000-8000-000000000002", "s_3", "s4"}
	meta := func(at time.Time, slot string) record.Meta {
		return record.Meta{Machine: m, Slot: slot, Client: "wy/0.5.0", Now: at}
	}
	send := func(r *record.Record) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"v": 1, "client": "wy/0.5.0", "records": []*record.Record{r}})
		rep, err := g.Ingest(ctx, dev, b, nil)
		if err != nil || len(rep.Rejected) > 0 {
			t.Fatalf("%+v %v", rep, err)
		}
	}
	items := func() []json.RawMessage {
		out := []json.RawMessage{}
		for _, id := range ids {
			for range rng.IntN(5) / 3 * (1 + rng.IntN(2)) { // none, once or twice
				it := map[string]any{"sessionId": id, "status": []string{"busy", "idle", "waiting", ""}[rng.IntN(4)], "cwd": "/w"}
				switch rng.IntN(4) {
				case 0:
					it["startedAt"] = t0.Add(time.Duration(rng.IntN(200)) * time.Minute).UnixMilli()
				case 1:
					it["startedAt"] = t0.Add(time.Duration(rng.IntN(200)) * time.Minute).Format(time.RFC3339)
				case 2:
					it["startedAt"] = "not a time"
				}
				b, _ := json.Marshal(it)
				out = append(out, b)
			}
		}
		if rng.IntN(8) == 0 {
			out = append(out, json.RawMessage(`"not an item"`), json.RawMessage(`{"status":"idle"}`))
		}
		return out
	}
	// Late and out of order records, two slots, incomplete lists, hook events and rows.
	for i := range 300 {
		at := t0.Add(time.Duration(i+rng.IntN(20)) * time.Minute)
		slot := []string{"~/.claude", "~/.claude", "~/.claude-2"}[rng.IntN(3)]
		id := ids[rng.IntN(len(ids))]
		var r *record.Record
		switch rng.IntN(6) {
		case 0:
			r, err = record.NewHookEvent(meta(at, slot), fmt.Appendf(nil, `{"session_id":%q,"cwd":"/w","hook_event_name":%q}`,
				id, []string{"UserPromptSubmit", "Stop", "SessionEnd", "PermissionRequest"}[rng.IntN(4)]), record.HookOptions{})
		case 1:
			r, err = record.NewTokenRows(meta(at, slot), record.TokenRowsPayload{Rows: []record.TokenRow{{Key: fmt.Sprint("msg_", i),
				SessionID: id, TS: at.Add(-time.Minute).Format(time.RFC3339Nano), Input: 1}}})
		default:
			r, err = record.NewSessionList(meta(at, slot), record.SessionListPayload{Complete: rng.IntN(4) > 0, Sessions: items()})
		}
		if err != nil {
			t.Fatal(err)
		}
		send(r)
	}
	check := func(when string) int {
		t.Helper()
		listed := 0
		if err := st.Write(ctx, func(tx *store.Tx) error {
			for _, id := range ids {
				for _, slot := range []string{"~/.claude", "~/.claude-2"} {
					for _, from := range []int64{0, t0.Add(150 * time.Minute).UnixMilli()} {
						a, err := listInputsFromRecords(tx, id, m, slot, from)
						if err != nil {
							return err
						}
						b, err := listInputsFromListed(tx, id, m, slot, from)
						if err != nil {
							return err
						}
						if len(a) != len(b) || len(a) > 0 && !reflect.DeepEqual(a, b) {
							t.Errorf("%s: %s %s from %d: %d inputs from the records, %d from session_listed", when, id, slot, from, len(a), len(b))
						}
						for _, in := range b {
							if in.List.Listed {
								listed++
							}
						}
					}
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return listed
	}
	if check("filled at ingest") == 0 {
		t.Fatal("no session was listed")
	}
	dump := func() []string {
		rows, err := st.R().Query(`SELECT session_id || ' ' || record_id || ' ' || status || ' ' || started_at FROM session_listed`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		sort.Strings(out)
		return out
	}
	atIngest := dump()
	// As a hub migrated to v29 finds it: nothing listed yet.
	if err := st.Write(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`DELETE FROM session_listed`); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE session_listed_state SET done = 0`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	steps := 0
	for done := false; !done; steps++ {
		if done, err = ListedStep(ctx, st, 7); err != nil {
			t.Fatal(err)
		}
	}
	if steps < 2 || !reflect.DeepEqual(atIngest, dump()) {
		t.Fatalf("backfilled in %d steps: %d rows, %d at ingest", steps, len(dump()), len(atIngest))
	}
	check("backfilled")
	if _, err := st.Prune(ctx, t0.Add(150*time.Minute), false); err != nil {
		t.Fatal(err)
	}
	if n := len(dump()); n == 0 || n >= len(atIngest) {
		t.Fatalf("%d rows after the prune, %d before", n, len(atIngest))
	}
	check("pruned")
}
