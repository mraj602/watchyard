package store

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// UntypedRecords runs under the write lock, so it finds the few untyped records by their own
// index and does not read every typed record of the same kinds.
func TestUntypedRecordsReadsOnlyUntyped(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "hub.db"), Options{NoBackupBeforeMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	kinds := []string{"provider_usage", "switch_move"}
	if err := s.Write(ctx, func(tx *Tx) error {
		if _, err := tx.EnsureMachine("m_1", "laptop", 1); err != nil {
			return err
		}
		if err := tx.InsertDevice(Device{ID: "dev_1", Kind: "machine", Name: "laptop", MachineID: "m_1", Scopes: []string{"write"}}, make([]byte, 32)); err != nil {
			return err
		}
		for i := range 20 {
			// Received in pairs, so the order also needs the id.
			kind := []string{"provider_usage", "switch_move", "switch_notice"}[i%3]
			id := fmt.Sprintf("r_%02d", i)
			if _, _, err := tx.InsertRecord(RawRecord{ID: id, DeviceID: "dev_1", MachineID: "m_1", Kind: kind, V: 1,
				TS: int64(100 - i), ReceivedAt: int64(i / 2), Body: []byte(`{}`)}); err != nil {
				return err
			}
			switch i {
			case 3:
				err = tx.MarkTyped(id, true, "")
			case 4:
				err = tx.MarkTyped(id, false, "bad payload")
			}
			if err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Write(ctx, func(tx *Tx) error {
		var got []string
		at, id := int64(0), ""
		for {
			recs, err := tx.UntypedRecords(kinds, at, id, 3)
			if err != nil {
				return err
			}
			for _, r := range recs {
				got = append(got, r.ID)
				at, id = r.ReceivedAt, r.ID
			}
			if len(recs) < 3 {
				break
			}
		}
		if g := strings.Join(got, " "); g != "r_00 r_01 r_06 r_07 r_09 r_10 r_12 r_13 r_15 r_16 r_18 r_19" {
			t.Errorf("untyped: %s", g)
		}
		rows, err := tx.QueryContext(ctx, `EXPLAIN QUERY PLAN `+untypedSQL(len(kinds)), 0, "", kinds[0], kinds[1], 3)
		if err != nil {
			return err
		}
		defer rows.Close()
		var plan []string
		for rows.Next() {
			var a, b, c int
			var d string
			if err := rows.Scan(&a, &b, &c, &d); err != nil {
				return err
			}
			plan = append(plan, d)
		}
		if p := strings.Join(plan, "; "); !strings.Contains(p, "record_untyped") {
			t.Errorf("plan: %s", p)
		}
		return rows.Err()
	}); err != nil {
		t.Fatal(err)
	}
}
