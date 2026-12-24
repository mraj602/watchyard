package store

import (
	"context"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

// merge stores one random reply: often a known key with other counts, sometimes a model or
// project that was unknown before.
func randomMerge(t *testing.T, s *Store, r *rand.Rand, seats []string) {
	t.Helper()
	n := r.IntN(400)
	pick := func(v ...string) string { return v[r.IntN(len(v))] }
	row := TokenRowIn{Key: fmt.Sprintf("msg_%03d", n), SessionID: fmt.Sprintf("s%d", n%7), RecordID: "r",
		// ts, session: fixed per key, as in a transcript
		TS: 1_700_000_000_000 + int64(n/3)*7*60_000, Project: pick("", "/a", "/b"), Model: pick("", "m1", "m2"),
		SeatID: seats[n%7%len(seats)], Input: r.Int64N(100), Output: r.Int64N(100), Cache5m: r.Int64N(9), Cache1h: r.Int64N(9),
		CacheRead: r.Int64N(1000)}
	if err := s.Write(context.Background(), func(tx *Tx) error { return tx.MergeTokenRow(row) }); err != nil {
		t.Fatal(err)
	}
}

// sameAsRaw compares the rollup's answers with token_row's own.
func sameAsRaw(t *testing.T, s *Store, seats []string) {
	t.Helper()
	ctx := context.Background()
	from := int64(1_700_000_000_000) / BucketMS * BucketMS
	for _, seat := range append([]string{"", SeatUnattributed}, seats...) {
		for _, f := range []AnalyticsFilter{
			{FromMS: from, ToMS: from + 4000*BucketMS, Seat: seat},
			{FromMS: from + 7*BucketMS, ToMS: from + 40*BucketMS, Seat: seat},
		} {
			// One millisecond off a bucket: answered from token_row, over the same rows.
			raw := f
			raw.FromMS, raw.ToMS = f.FromMS-1, f.ToMS-1
			var inEdge int
			if err := s.r.QueryRow(`SELECT count(*) FROM token_row WHERE ts IN (?, ?)`, f.FromMS-1, f.ToMS-1).Scan(&inEdge); err != nil || inEdge != 0 {
				t.Fatal("test rows on the range edge", err)
			}
			got, err := s.TokenBuckets(ctx, f)
			if err != nil {
				t.Fatal(err)
			}
			want, err := s.TokenBuckets(ctx, raw)
			if err != nil {
				t.Fatal(err)
			}
			sortBuckets(got)
			sortBuckets(want)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("buckets %+v:\n got %v\nwant %v", f, got, want)
			}
			gs, err := s.TokenSessions(ctx, f)
			if err != nil {
				t.Fatal(err)
			}
			ws, err := s.TokenSessions(ctx, raw)
			if err != nil {
				t.Fatal(err)
			}
			sortSessions(gs)
			sortSessions(ws)
			if !reflect.DeepEqual(gs, ws) {
				t.Fatalf("sessions %+v:\n got %v\nwant %v", f, gs, ws)
			}
		}
	}
}

func sortBuckets(b []TokenBucket) {
	slices.SortFunc(b, func(x, y TokenBucket) int {
		return compareStr(fmt.Sprint(x.StartMS, "|", x.Seat, "|", x.Model), fmt.Sprint(y.StartMS, "|", y.Seat, "|", y.Model))
	})
}

func sortSessions(s []TokenSession) {
	slices.SortFunc(s, func(x, y TokenSession) int {
		return compareStr(x.Session+"|"+x.Seat+"|"+x.Project+"|"+x.Model, y.Session+"|"+y.Seat+"|"+y.Project+"|"+y.Model)
	})
}

func compareStr(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// The rollup answers as token_row does while older rows are summed in batches between new
// and repeated replies, and after seats are filled in.
func TestRollupEqualsRaw(t *testing.T) {
	ctx := context.Background()
	s, err := openSeeded(ctx, filepath.Join(t.TempDir(), "hub.db"), Options{NoBackupBeforeMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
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
	seats := []string{"", "seat1"}
	r := rand.New(rand.NewPCG(1, 2))
	if done, err := s.RollupDone(ctx); err != nil || !done {
		t.Fatalf("a new database: done %v %v", done, err)
	}
	for range 300 {
		randomMerge(t, s, r, seats)
	}
	sameAsRaw(t, s, []string{"seat1"})

	// As a hub that upgrades: rows are there, nothing is summed.
	if err := s.Write(ctx, func(tx *Tx) error {
		if _, err := tx.exec(`DELETE FROM token_rollup`); err != nil {
			return err
		}
		_, err := tx.exec(`UPDATE token_rollup_state SET upto_ts = -9223372036854775807, upto_key = '', done = 0`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	steps := 0
	for done := false; !done; steps++ {
		if done, err = s.RollupStep(ctx, 17); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			randomMerge(t, s, r, seats)
		}
		if steps%5 == 2 {
			if err := s.Write(ctx, func(tx *Tx) error { return tx.backfillSeat(fmt.Sprintf("s%d", (steps/5)*2%7), "seat1") }); err != nil {
				t.Fatal(err)
			}
		}
		if steps > 1000 {
			t.Fatal("the backfill does not end")
		}
	}
	if steps < 5 {
		t.Fatalf("only %d steps", steps)
	}
	sameAsRaw(t, s, []string{"seat1"})
	if err := s.Write(ctx, func(tx *Tx) error { return tx.backfillSeat("s0", "seat1") }); err != nil {
		t.Fatal(err)
	}
	sameAsRaw(t, s, []string{"seat1"})
}

// Prune in small transactions keeps the analytics sums, and the same rows sent again are not
// counted twice.
func TestPruneKeepsRollup(t *testing.T) {
	ctx := context.Background()
	s, err := openSeeded(ctx, filepath.Join(t.TempDir(), "hub.db"), Options{NoBackupBeforeMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	defer func(a, b int, c time.Duration) { pruneRecords, pruneRows, prunePause = a, b, c }(pruneRecords, pruneRows, prunePause)
	pruneRows, prunePause = 7, 0
	send := func() {
		r := rand.New(rand.NewPCG(3, 4))
		for range 200 {
			randomMerge(t, s, r, []string{""})
		}
	}
	all := AnalyticsFilter{FromMS: 0, ToMS: 2_000_000_000_000 / BucketMS * BucketMS}
	totals := func() (c Counts) {
		b, err := s.TokenBuckets(ctx, all)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range b {
			c.Input, c.Output, c.CacheRead, c.Replies = c.Input+x.Input, c.Output+x.Output, c.CacheRead+x.CacheRead, c.Replies+x.Replies
		}
		return c
	}
	send()
	before := totals()
	cut := time.UnixMilli(1_700_000_000_000 + 60*7*60_000)
	dry, err := s.Prune(ctx, cut, true)
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.Prune(ctx, cut, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.TokenRows == 0 || res.TokenRows != dry.TokenRows {
		t.Fatalf("removed %d token rows, dry run said %d", res.TokenRows, dry.TokenRows)
	}
	var left int64
	if err := s.r.QueryRow(`SELECT count(*) FROM token_row`).Scan(&left); err != nil || left == 0 || left+res.TokenRows != before.Replies {
		t.Fatalf("left %d of %d: %v", left, before.Replies, err)
	}
	if got := totals(); got != before {
		t.Fatalf("after prune %+v, want %+v", got, before)
	}
	// The same transcripts again (a rescan): the pruned rows stay out.
	send()
	if got := totals(); got.Replies != before.Replies {
		t.Fatalf("after a resend %d replies, want %d", got.Replies, before.Replies)
	}
}
