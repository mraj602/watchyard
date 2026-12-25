package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// A prune stopped between two of its transactions leaves no 15-minute bucket half deleted: a
// pruned row sent again would then be counted twice.
func TestPruneStopsOnBucket(t *testing.T) {
	s, err := openSeeded(context.Background(), filepath.Join(t.TempDir(), "hub.db"), Options{NoBackupBeforeMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	defer func(n int, d time.Duration) { pruneRows, prunePause = n, d }(pruneRows, prunePause)
	pruneRows, prunePause = 3, time.Hour
	base := int64(1_700_000_000_000) / BucketMS * BucketMS
	send := func() {
		if err := s.Write(context.Background(), func(tx *Tx) error {
			for i := range 20 { // 10 rows in each of two buckets
				if err := tx.MergeTokenRow(TokenRowIn{Key: string(rune('a' + i)), SessionID: "s", RecordID: "r",
					TS: base + int64(i/10)*BucketMS + int64(i), Input: 1}); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	send()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := s.Prune(ctx, time.UnixMilli(base+5*BucketMS), false); err == nil {
		t.Fatal("the prune was not stopped half way")
	}
	send()
	var replies, rows int64
	if err := s.r.QueryRow(`SELECT (SELECT sum(replies) FROM token_rollup), (SELECT count(*) FROM token_row)`).Scan(&replies, &rows); err != nil {
		t.Fatal(err)
	}
	if replies != 20 || rows != 10 {
		t.Fatalf("%d replies counted (want 20), %d rows left (want 10)", replies, rows)
	}
}
