package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// What keeps ingest cheap on a small hub (BenchmarkIngestTokenRows in ../ingest times it): a
// batch compiles its statements once, a new row is not read back, and the lookup for pruned
// rows is made only for a row from a time that was pruned.
func TestMergeTokenRowStatements(t *testing.T) {
	ctx := context.Background()
	s, err := openSeeded(ctx, filepath.Join(t.TempDir(), "hub.db"), Options{NoBackupBeforeMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UnixMilli()
	merge := func(want int, prefix string, ts int64) {
		t.Helper()
		if err := s.Write(ctx, func(tx *Tx) error {
			for i := range 50 {
				if err := tx.MergeTokenRow(TokenRowIn{Key: fmt.Sprintf("%s%d", prefix, i), SessionID: "s", TS: ts, Input: 1, RecordID: "r"}); err != nil {
					return err
				}
			}
			if len(tx.stmts) != want {
				t.Errorf("%s: %d statements, want %d", prefix, len(tx.stmts), want)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	// The mark, the insert, the sum.
	merge(3, "new", now)
	if err := s.Write(ctx, func(tx *Tx) error {
		_, err := tx.exec(`UPDATE token_rollup_state SET pruned_to = ? WHERE id = 1`, now-BucketMS)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	merge(3, "after-prune", now)
	// And the read of the row, the lookup, the merging upsert.
	merge(5, "before-prune", now-2*BucketMS)
}
