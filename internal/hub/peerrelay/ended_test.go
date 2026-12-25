package peerrelay

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/hub/store"
	"github.com/mraj602/watchyard/internal/hub/store/storetest"
)

// peers.md 3.3: the hub says which ended sessions an address names.
func TestEnded(t *testing.T) {
	ctx := context.Background()
	st, err := storetest.Open(ctx, filepath.Join(t.TempDir(), "hub.db"), store.Options{NoBackupBeforeMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()
	ms := now.UnixMilli()
	const machine = "m_01JA2W5N0G8H3Q7S2V6X9Y1Z4K"
	ids := []string{"11111111-live", "22222222-over"}
	err = st.Write(ctx, func(tx *store.Tx) error {
		if _, err := tx.EnsureMachine(machine, "desk", ms); err != nil {
			return err
		}
		seat, err := tx.UpsertSeat(store.SeatKey{Account: "acc-1", Org: "org-1"}, ms)
		if err != nil {
			return err
		}
		if err := tx.SeatLook(seat, "work", "", nil); err != nil {
			return err
		}
		for _, id := range ids {
			if err := tx.InsertSession(store.SessionRow{ID: id, SeatID: seat, MachineID: machine, Name: "api", StartedAt: ms, LastEventAt: ms}); err != nil {
				return err
			}
		}
		return tx.PutFold(ids[1], store.FoldRow{State: "ended", Since: ms, UpdatedAt: ms, LastEventAt: ms})
	})
	if err != nil {
		t.Fatal(err)
	}
	r := New(st, nil, func() time.Time { return now }, nil)
	for find, want := range map[string]int{ids[1]: 1, "22222222": 1, "API@work.desk": 1, ids[0]: 0, "2222": 0, "other": 0} {
		got, err := r.ended(ctx, find)
		if err != nil || len(got) != want || (want == 1 && got[0].Session != ids[1]) {
			t.Errorf("%s: %+v %v", find, got, err)
		}
	}
}
