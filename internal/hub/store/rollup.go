package store

// token_rollup is token_row summed per 15-minute bucket (analytics.md 3). Every writer of
// token_row keeps it in step in the same transaction: MergeTokenRow and backfillSeat. Prune
// removes token rows and leaves their sums.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// rollupMark is token_rollup_state: which token rows are summed already.
type rollupMark struct {
	ts   int64
	key  string
	done bool
	// prunedTo is the time before which Prune has removed token rows (0 = never).
	prunedTo int64
}

func (m rollupMark) counted(ts int64, key string) bool {
	return m.done || ts < m.ts || (ts == m.ts && key <= m.key)
}

func scanMark(row *sql.Row) (m rollupMark, err error) {
	err = row.Scan(&m.ts, &m.key, &m.done, &m.prunedTo)
	return m, err
}

const rollupMarkSQL = `SELECT upto_ts, upto_key, done, pruned_to FROM token_rollup_state WHERE id = 1`

// RollupDone says whether token_rollup covers every token row.
func (s *Store) RollupDone(ctx context.Context) (bool, error) {
	m, err := scanMark(s.r.QueryRowContext(ctx, rollupMarkSQL))
	return m.done, err
}

// rollupState is the mark as this transaction sees it, read once. It serves MergeTokenRow
// only: RollupStep and Prune change the table in transactions that merge no rows.
func (tx *Tx) rollupState() (rollupMark, error) {
	if tx.mark != nil {
		return *tx.mark, nil
	}
	m, err := scanMark(tx.rowPrepared(rollupMarkSQL))
	if err == nil {
		tx.mark = &m
	}
	return m, err
}

// rollupRow is what one token_row adds to token_rollup.
type rollupRow struct {
	bucket, ts                    int64
	session, seat, model, project string
	c                             Counts
}

// rollupRowOf reads a token row by key; ok is false when there is none.
func (tx *Tx) rollupRowOf(key string) (r rollupRow, ok bool, err error) {
	c := &r.c
	err = tx.rowPrepared(`SELECT ts, session_id, coalesce(seat_id, ''), coalesce(model, ''), coalesce(project, ''),
		input, output, cache_5m, cache_1h, cache_read FROM token_row WHERE key = ?`, key).
		Scan(&r.ts, &r.session, &r.seat, &r.model, &r.project, &c.Input, &c.Output, &c.Cache5m, &c.Cache1h, &c.CacheRead)
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	r.bucket = r.ts / BucketMS * BucketMS
	c.Replies = 1
	return r, err == nil, err
}

const rollupUpsert = ` ON CONFLICT (bucket, session_id, seat_id, model, project) DO UPDATE SET
	input = input + excluded.input, output = output + excluded.output, cache_5m = cache_5m + excluded.cache_5m,
	cache_1h = cache_1h + excluded.cache_1h, cache_read = cache_read + excluded.cache_read,
	replies = replies + excluded.replies, first_ts = min(first_ts, excluded.first_ts), last_ts = max(last_ts, excluded.last_ts)`

func (tx *Tx) rollupAdd(r rollupRow) error {
	_, err := tx.execPrepared(`INSERT INTO token_rollup (bucket, session_id, seat_id, model, project, input, output, cache_5m, cache_1h,
		cache_read, replies, first_ts, last_ts) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`+rollupUpsert,
		r.bucket, r.session, r.seat, r.model, r.project, r.c.Input, r.c.Output, r.c.Cache5m, r.c.Cache1h, r.c.CacheRead,
		r.c.Replies, r.ts, r.ts)
	return err
}

// rowWasPruned says that a token row which is not stored was summed and pruned before: its
// bucket has a sum for the session and no rows, so storing it again would count it twice.
// A resent record or a rescan of old transcripts gets here.
func (tx *Tx) rowWasPruned(session string, ts int64) (bool, error) {
	bucket := ts / BucketMS * BucketMS
	var pruned bool
	err := tx.rowPrepared(`SELECT EXISTS (SELECT 1 FROM token_rollup WHERE bucket = ? AND session_id = ?)
		AND NOT EXISTS (SELECT 1 FROM token_row WHERE ts >= ? AND ts < ? AND +session_id = ?)
		AND (SELECT done FROM token_rollup_state WHERE id = 1)`, bucket, session, bucket, bucket+BucketMS, session).Scan(&pruned)
	return pruned, err
}

// rollupChange moves a counted token row from what it added before to what it adds now.
func (tx *Tx) rollupChange(old, cur rollupRow) error {
	if old == cur {
		return nil
	}
	if old.seat == cur.seat && old.model == cur.model && old.project == cur.project {
		d := cur
		d.c = Counts{Input: cur.c.Input - old.c.Input, Output: cur.c.Output - old.c.Output, Cache5m: cur.c.Cache5m - old.c.Cache5m,
			Cache1h: cur.c.Cache1h - old.c.Cache1h, CacheRead: cur.c.CacheRead - old.c.CacheRead}
		return tx.rollupAdd(d)
	}
	// The row got a model or a project: it leaves its group.
	group := []any{old.bucket, old.session, old.seat, old.model, old.project}
	const where = ` WHERE bucket = ? AND session_id = ? AND seat_id = ? AND model = ? AND project = ?`
	if _, err := tx.exec(`UPDATE token_rollup SET input = input - ?, output = output - ?, cache_5m = cache_5m - ?,
		cache_1h = cache_1h - ?, cache_read = cache_read - ?, replies = replies - 1`+where,
		append([]any{old.c.Input, old.c.Output, old.c.Cache5m, old.c.Cache1h, old.c.CacheRead}, group...)...); err != nil {
		return err
	}
	if _, err := tx.exec(`DELETE FROM token_rollup`+where+` AND replies <= 0`, group...); err != nil {
		return err
	}
	// Its time may have been the group's first or last one.
	const rows = ` FROM token_row WHERE ts >= ? AND ts < ? AND +session_id = ? AND coalesce(seat_id, '') = ?
		AND coalesce(model, '') = ? AND coalesce(project, '') = ?`
	of := []any{old.bucket, old.bucket + BucketMS, old.session, old.seat, old.model, old.project}
	args := append(append(append([]any{}, of...), of...), group...)
	if _, err := tx.exec(`UPDATE token_rollup SET first_ts = coalesce((SELECT min(ts)`+rows+`), first_ts),
		last_ts = coalesce((SELECT max(ts)`+rows+`), last_ts)`+where, args...); err != nil {
		return err
	}
	return tx.rollupAdd(cur)
}

// rollupSeat moves a session's unattributed sums to its seat (backfillSeat).
func (tx *Tx) rollupSeat(session, seat string) error {
	res, err := tx.exec(`INSERT INTO token_rollup (bucket, session_id, seat_id, model, project, input, output, cache_5m, cache_1h,
		cache_read, replies, first_ts, last_ts)
		SELECT bucket, session_id, ?, model, project, input, output, cache_5m, cache_1h, cache_read, replies, first_ts, last_ts
		FROM token_rollup WHERE session_id = ? AND seat_id = ''`+rollupUpsert, seat, session)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	_, err = tx.exec(`DELETE FROM token_rollup WHERE session_id = ? AND seat_id = ''`, session)
	return err
}

// RollupStep sums up to n more of the token rows that were stored before token_rollup, in
// one short write transaction, and says whether all are summed. It is safe to stop after any
// step: the next one continues from the mark it committed.
func (s *Store) RollupStep(ctx context.Context, n int) (done bool, err error) {
	if done, err = s.RollupDone(ctx); err != nil || done {
		return done, err
	}
	err = s.Write(ctx, func(tx *Tx) error {
		m, err := scanMark(tx.queryRow(rollupMarkSQL))
		if err != nil || m.done {
			done = m.done
			return err
		}
		var endTS int64
		var endKey string
		upto, args := "", []any{int64(BucketMS), int64(BucketMS), m.ts, m.key}
		err = tx.queryRow(`SELECT ts, key FROM token_row WHERE (ts, key) > (?, ?) ORDER BY ts, key LIMIT 1 OFFSET ?`,
			m.ts, m.key, max(n, 1)-1).Scan(&endTS, &endKey)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			done, endTS, endKey = true, m.ts, m.key
		case err != nil:
			return err
		default:
			upto, args = ` AND (ts, key) <= (?, ?)`, append(args, endTS, endKey)
		}
		if _, err := tx.exec(`INSERT INTO token_rollup (bucket, session_id, seat_id, model, project, input, output, cache_5m,
			cache_1h, cache_read, replies, first_ts, last_ts)
			SELECT ts / ? * ?, session_id, coalesce(seat_id, ''), coalesce(model, ''), coalesce(project, ''), sum(input), sum(output),
			sum(cache_5m), sum(cache_1h), sum(cache_read), count(*), min(ts), max(ts)
			FROM token_row WHERE (ts, key) > (?, ?)`+upto+` GROUP BY 1, 2, 3, 4, 5`+rollupUpsert, args...); err != nil {
			return err
		}
		_, err = tx.exec(`UPDATE token_rollup_state SET upto_ts = ?, upto_key = ?, done = ? WHERE id = 1`, endTS, endKey, done)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("store: rollup: %w", err)
	}
	return done, nil
}
