package peerrelay

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/hub/store"
)

// peers.md 3.3: a session a move resumed under a new id is named by its old id and old
// handle too, as reported by its own machine's switch_move records (chains included).
func TestDirectoryForkedSession(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "hub.db"), store.Options{NoBackupBeforeMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()
	ms := now.UnixMilli()
	const desk, other = "m_01JA2W5N0G8H3Q7S2V6X9Y1Z4K", "m_01JA2W5N0G8H3Q7S2V6X9Y1Z4M"
	const first, second, third = "11111111-first", "22222222-second", "33333333-third"
	err = st.Write(ctx, func(tx *store.Tx) error {
		if _, err := tx.EnsureMachine(desk, "desk", ms); err != nil {
			return err
		}
		if _, err := tx.EnsureMachine(other, "other", ms); err != nil {
			return err
		}
		if err := tx.InsertDevice(store.Device{ID: "dev_d", Kind: "machine", Name: "desk", MachineID: desk, CreatedAt: ms}, make([]byte, 32)); err != nil {
			return err
		}
		for i, s := range []struct{ id, label, machine string }{{first, "work", desk}, {second, "personal", desk}, {third, "spare", desk}, {"44444444-else", "work", other}} {
			seat, err := tx.UpsertSeat(store.SeatKey{Account: "acc-" + s.label, Org: "org-1"}, ms)
			if err != nil {
				return err
			}
			if err := tx.SeatLook(seat, s.label, "", nil); err != nil {
				return err
			}
			if err := tx.InsertSession(store.SessionRow{ID: s.id, SeatID: seat, MachineID: s.machine, Name: "api", StartedAt: ms + int64(i), LastEventAt: ms}); err != nil {
				return err
			}
		}
		for _, id := range []string{first, second} {
			if err := tx.PutFold(id, store.FoldRow{State: "ended", Since: ms, UpdatedAt: ms, LastEventAt: ms}); err != nil {
				return err
			}
		}
		for i, m := range []struct{ machine, from, to string }{{desk, first, second}, {desk, second, third},
			// Another machine cannot claim a session of this one as its own session's past.
			{other, third, "44444444-else"},
			// Nor hide its true past by naming it as what its own session became.
			{other, "44444444-else", third}} {
			body, _ := json.Marshal(map[string]any{"payload": map[string]any{"session_id": m.from, "resumed_as": m.to}})
			if _, _, err := tx.InsertRecord(store.RawRecord{ID: m.from + m.to, DeviceID: "dev_d", MachineID: m.machine, Kind: "switch_move",
				V: 1, TS: ms + int64(i), ReceivedAt: ms, Body: body}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	r := New(st, nil, func() time.Time { return now }, nil)
	dir, err := r.Directory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range dir {
		switch w.Session {
		case third:
			if !slices.Equal(w.PastIDs, []string{second, first}) || !slices.Equal(w.MovedFrom, []string{"api@personal.desk", "api@work.desk"}) {
				t.Errorf("third: %+v", w)
			}
		default:
			if len(w.PastIDs) != 0 {
				t.Errorf("%s: past ids %v", w.Session, w.PastIDs)
			}
		}
	}
}
