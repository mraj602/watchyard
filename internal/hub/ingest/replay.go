package ingest

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/hub/store"
	"github.com/mraj602/watchyard/internal/record"
)

// replayKinds are the kinds added since the first release whose records may be applied long
// after they arrived: each handler keeps the newer fact or stores a record once. Not here:
// switch_notice and direct_push, which are about an alert whose time has passed.
var replayKinds = []string{record.KindMachineInfo, record.KindAccountLease, record.KindAccountVerdicts,
	record.KindSwitchMove, record.KindProviderUsage, record.KindJobOutcome}

// TypeCursor is how far TypeStoredStep has got; the zero value starts at the beginning.
type TypeCursor struct {
	ReceivedAt int64
	ID         string
	Typed      int // records typed or marked with a type_error so far
}

// TypeStoredStep types up to n records an older hub stored untyped because it did not know
// their kind (record.md 5), in one write transaction, and says whether none are left. The
// hub remembers the kinds it has done this for, so it looks once per upgrade that adds one.
// No alerts come of it.
func TypeStoredStep(ctx context.Context, st *store.Store, cur *TypeCursor, n int) (done bool, err error) {
	mark := strings.Join(replayKinds, ",")
	if st.AlertSettingString(ctx, store.SettingTypedKinds) == mark {
		return true, nil
	}
	n = max(n, 1)
	next := *cur
	err = st.Write(ctx, func(tx *store.Tx) error {
		if err := frozenCheck(tx); err != nil {
			return err
		}
		next = *cur
		recs, err := tx.UntypedRecords(replayKinds, next.ReceivedAt, next.ID, n)
		if err != nil {
			return err
		}
		ch := Changes{Sessions: map[string]SessionChange{}, Seats: map[string]bool{}, Machines: map[string]bool{}}
		t := &typer{tx: tx, ch: &ch, prev: map[string]string{}, now: time.Now().UnixMilli(), late: true}
		for _, r := range recs {
			next.ReceivedAt, next.ID = r.ReceivedAt, r.ID
			var rec record.Record
			// A newer v stays stored for a hub that reads it.
			if json.Unmarshal(r.Body, &rec) != nil || rec.V > record.Version {
				continue
			}
			t.dev = store.Device{ID: r.DeviceID, Name: r.DeviceName}
			if err := t.typeOne(&rec, tm(r.TS), r.DeviceName); err != nil {
				return err
			}
			next.Typed++
		}
		if done = len(recs) < n; done {
			v, _ := json.Marshal(mark)
			return tx.PutAlertSetting(store.SettingTypedKinds, v, tx.NowMS())
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	*cur = next
	return done, nil
}
