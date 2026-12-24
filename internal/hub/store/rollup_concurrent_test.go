package store

import (
	"context"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

// While replies arrive (new ones, and old ones again), seats are filled in and rows from
// before the rollup are summed, prunes go on: the reports then equal those of a hub that got
// the same records and never pruned.
func TestRollupConcurrentEqualsUnpruned(t *testing.T) {
	ctx := context.Background()
	open := func() *Store {
		s, err := openSeeded(ctx, filepath.Join(t.TempDir(), "hub.db"), Options{NoBackupBeforeMigrate: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		if err := s.Write(ctx, func(tx *Tx) error {
			for _, q := range []string{
				`INSERT INTO account (uuid, first_seen, last_seen) VALUES ('a', 1, 1)`,
				`INSERT INTO org (uuid, first_seen, last_seen) VALUES ('o', 1, 1)`,
				`INSERT INTO seat (id, account_uuid, org_uuid, created_at) VALUES ('seat1', 'a', 'o', 1)`,
			} {
				if _, err := tx.exec(q); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return s
	}
	defer func(n int, d time.Duration) { pruneRows, prunePause = n, d }(pruneRows, prunePause)
	pruneRows, prunePause = 11, 0
	base := int64(1_700_000_000_000) / BucketMS * BucketMS
	row := func(i int) TokenRowIn {
		return TokenRowIn{Key: fmt.Sprintf("m%05d", i), SessionID: fmt.Sprintf("s%d", i%5), RecordID: "r", TS: base + int64(i)*40_000,
			Project: fmt.Sprintf("/p%d", i%2), Model: fmt.Sprintf("m%d", i%3), Input: int64(i), Output: int64(i % 7), CacheRead: 3}
	}
	pruned, whole := open(), open()
	merge := func(s *Store, i int) {
		if err := s.Write(ctx, func(tx *Tx) error { return tx.MergeTokenRow(row(i)) }); err != nil {
			t.Error(err)
		}
	}
	const before, all = 600, 1500
	for i := range before {
		merge(pruned, i)
		merge(whole, i)
	}
	// The rows so far were stored before token_rollup existed.
	if err := pruned.Write(ctx, func(tx *Tx) error {
		if _, err := tx.exec(`DELETE FROM token_rollup`); err != nil {
			return err
		}
		_, err := tx.exec(`UPDATE token_rollup_state SET upto_ts = -9223372036854775807, upto_key = '', done = 0`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, work := range []func(){
		func() {
			for i := before; i < all; i++ {
				merge(pruned, i)
			}
		},
		func() {
			r := rand.New(rand.NewPCG(5, 6))
			for range 900 {
				merge(pruned, r.IntN(before))
			}
		},
		func() {
			for done := false; !done; {
				var err error
				if done, err = pruned.RollupStep(ctx, 23); err != nil {
					t.Error(err)
					return
				}
			}
		},
		func() {
			for i := 1; i <= 20; i++ {
				if _, err := pruned.Prune(ctx, time.UnixMilli(base+int64(i*before/20)*40_000), false); err != nil {
					t.Error(err)
				}
			}
		},
		func() {
			for i := range 5 {
				time.Sleep(20 * time.Millisecond)
				if err := pruned.Write(ctx, func(tx *Tx) error { return tx.backfillSeat(fmt.Sprintf("s%d", i), "seat1") }); err != nil {
					t.Error(err)
				}
			}
		},
	} {
		wg.Add(1)
		go func() { defer wg.Done(); work() }()
	}
	wg.Wait()
	for i := before; i < all; i++ {
		merge(whole, i)
	}
	for _, s := range []*Store{pruned, whole} { // rows that came after their session's backfill
		for i := range 5 {
			if err := s.Write(ctx, func(tx *Tx) error { return tx.backfillSeat(fmt.Sprintf("s%d", i), "seat1") }); err != nil {
				t.Fatal(err)
			}
		}
	}
	var rows int
	if err := pruned.r.QueryRow(`SELECT count(*) FROM token_row`).Scan(&rows); err != nil || rows >= all-before/2 {
		t.Fatalf("%d rows left: nothing was pruned (%v)", rows, err)
	}
	f := AnalyticsFilter{FromMS: base, ToMS: base + 1000*BucketMS}
	raw := AnalyticsFilter{FromMS: f.FromMS, ToMS: f.ToMS + 1} // off a bucket: from token_row
	got, err := pruned.TokenBuckets(ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	want, err := whole.TokenBuckets(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	sortBuckets(got)
	sortBuckets(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("buckets:\n got %v\nwant %v", got, want)
	}
	gs, err := pruned.TokenSessions(ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := whole.TokenSessions(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	sortSessions(gs)
	sortSessions(ws)
	if !reflect.DeepEqual(gs, ws) {
		t.Fatalf("sessions:\n got %v\nwant %v", gs, ws)
	}
}
