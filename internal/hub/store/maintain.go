package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// BackupName is the default backup file name for time t: hub-<UTC time>.db (paths.md 3).
func BackupName(t time.Time) string {
	return "hub-" + t.UTC().Format("20060102T150405Z") + ".db"
}

// Backup writes a consistent copy of the live database to `to` with VACUUM INTO, which
// runs as a read transaction: ingest keeps working while it runs. The copy is a complete,
// compacted database (no -wal needed). `to` must not exist.
func (s *Store) Backup(ctx context.Context, to string) error {
	return backupDB(ctx, s.path, to)
}

// BackupFile is `wy hub backup`: Backup of the database at path without opening it as a
// Store, so nothing is created or migrated and the copy has the schema the hub has now, the
// one the running (perhaps older) hub can read.
func BackupFile(ctx context.Context, path, to string) error {
	v, err := ReadSchemaVersion(ctx, path)
	if err != nil {
		return fmt.Errorf("store: backup of %s: %w", path, err)
	}
	if v == 0 {
		return fmt.Errorf("store: backup: no hub database at %s", path)
	}
	return backupDB(ctx, path, to)
}

func backupDB(ctx context.Context, path, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	// VACUUM INTO needs a connection that may write the target file (the read pool is
	// query_only), and must not take the writer connection, so ingest is not blocked.
	db, err := sql.Open("sqlite", dsn(path, 30*time.Second, false))
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := vacuumInto(ctx, db, to); err != nil {
		return fmt.Errorf("store: backup to %s: %w", to, err)
	}
	return os.Chmod(to, 0o600)
}

// PruneResult counts what Prune removed (or would remove).
type PruneResult struct {
	Records, HookEvents, LimitSamples, WebUsage, TokenRows, LimitHits, AccountLeases int64
	// RecordKinds is the records a dry run would remove, by kind, biggest first.
	RecordKinds []RecordKindSize
}

// RecordKindSize is how many records of one kind, and the bytes of their bodies.
type RecordKindSize struct {
	Kind         string
	Count, Bytes int64
}

// How many rows one Prune transaction deletes (a record carries its whole body), and the
// least time it leaves the writer to others between two transactions.
var (
	pruneRecords = 500
	pruneRows    = 2000
	prunePause   = 100 * time.Millisecond
)

// Prune removes raw and fine-grained rows older than before (record ts, sample ts), as `wy
// hub prune` and the hub's retention. It never removes seats, accounts, orgs, machines,
// slots, slot logins, sessions, session_state, session_transition, usage_window,
// history_day, devices or token_rollup: everything the board needs to show a summary stays.
//
// Removed: record rows with ts < before (hook_event rows go with them by ON DELETE
// CASCADE), limit_sample, web_usage, token_row, limit_hit and account_lease rows with ts <
// before. token_row is cut at the start of before's 15-minute bucket, so that a bucket of
// token_rollup has all of its rows or none.
//
// It deletes in small transactions, so ingest goes on beside it; stopped half way, what is
// left goes next time. With dryRun the counts are computed and nothing is deleted.
func (s *Store) Prune(ctx context.Context, before time.Time, dryRun bool) (PruneResult, error) {
	var res PruneResult
	ms := before.UnixMilli()
	tokenMS := ms / BucketMS * BucketMS
	err := func() error {
		if dryRun {
			return s.pruneCount(ctx, ms, tokenMS, &res)
		}
		// Token rows must be in token_rollup before they go.
		for {
			done, err := s.RollupStep(ctx, pruneRows)
			if err != nil || done {
				if err != nil {
					return err
				}
				break
			}
			if err := pause(ctx, 0); err != nil {
				return err
			}
		}
		if err := s.pruneRecordRows(ctx, ms, &res); err != nil {
			return err
		}
		for _, t := range []struct {
			table string
			cut   int64
			dst   *int64
		}{{"limit_sample", ms, &res.LimitSamples}, {"web_usage", ms, &res.WebUsage},
			{"limit_hit", ms, &res.LimitHits}, {"account_lease", ms, &res.AccountLeases}} {
			q := `DELETE FROM ` + t.table + ` WHERE rowid IN (SELECT rowid FROM ` + t.table + ` WHERE ts < ? LIMIT ?)`
			for {
				start := time.Now()
				var n int64
				if err := s.Write(ctx, func(tx *Tx) error {
					r, err := tx.exec(q, t.cut, pruneRows)
					if err == nil {
						n, err = r.RowsAffected()
					}
					return err
				}); err != nil {
					return err
				}
				*t.dst += n
				if n < int64(pruneRows) {
					break
				}
				if err := pause(ctx, time.Since(start)); err != nil {
					return err
				}
			}
		}
		return s.pruneTokenRows(ctx, tokenMS, &res)
	}()
	if err != nil {
		return res, fmt.Errorf("store: prune: %w", err)
	}
	if !dryRun {
		// Give the space back to the file system; outside the transaction.
		s.mu.Lock()
		_, _ = s.w.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
		s.mu.Unlock()
	}
	return res, nil
}

// pruneTokenRows deletes the token rows before cut, about pruneRows a transaction but always
// whole 15-minute buckets: rowWasPruned takes a bucket that still has rows as not pruned, so
// a bucket half deleted (a prune stopped or paused there) would count a resent row twice.
func (s *Store) pruneTokenRows(ctx context.Context, cut int64, res *PruneResult) error {
	for {
		start := time.Now()
		var n int64
		end := cut
		if err := s.Write(ctx, func(tx *Tx) error {
			var ts int64
			err := tx.queryRow(`SELECT ts FROM token_row WHERE ts < ? ORDER BY ts LIMIT 1 OFFSET ?`, cut, pruneRows-1).Scan(&ts)
			switch {
			case err == nil:
				end = min(cut, ts/BucketMS*BucketMS+BucketMS)
			case !errors.Is(err, sql.ErrNoRows):
				return err
			}
			// From here on MergeTokenRow checks a row this old against the sums.
			if _, err := tx.exec(`UPDATE token_rollup_state SET pruned_to = max(pruned_to, ?) WHERE id = 1`, cut); err != nil {
				return err
			}
			r, err := tx.exec(`DELETE FROM token_row WHERE ts < ?`, end)
			if err == nil {
				n, err = r.RowsAffected()
			}
			return err
		}); err != nil {
			return err
		}
		res.TokenRows += n
		if end == cut {
			return nil
		}
		if err := pause(ctx, time.Since(start)); err != nil {
			return err
		}
	}
}

// pause leaves the writer to others for as long as the last step took, at least prunePause.
func pause(ctx context.Context, took time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(max(took, prunePause)):
		return nil
	}
}

// recordKinds lists the kinds in record, stepping along the (kind, ts) index.
const recordKinds = `WITH RECURSIVE k(kind) AS (
	SELECT min(kind) FROM record
	UNION ALL SELECT (SELECT min(kind) FROM record WHERE kind > k.kind) FROM k WHERE k.kind IS NOT NULL)
	SELECT kind FROM k WHERE kind IS NOT NULL`

func (s *Store) pruneRecordRows(ctx context.Context, ms int64, res *PruneResult) error {
	kinds, err := s.recordKindList(ctx)
	if err != nil {
		return err
	}
	const batch = `SELECT id FROM record WHERE kind = ? AND ts < ? ORDER BY ts, id LIMIT ?`
	for _, kind := range kinds {
		for {
			start := time.Now()
			var n, hooks int64
			if err := s.Write(ctx, func(tx *Tx) error {
				if err := tx.queryRow(`SELECT count(*) FROM hook_event WHERE record_id IN (`+batch+`)`, kind, ms, pruneRecords).Scan(&hooks); err != nil {
					return err
				}
				r, err := tx.exec(`DELETE FROM record WHERE id IN (`+batch+`)`, kind, ms, pruneRecords)
				if err == nil {
					n, err = r.RowsAffected()
				}
				return err
			}); err != nil {
				return err
			}
			res.Records += n
			res.HookEvents += hooks
			if n < int64(pruneRecords) {
				break
			}
			if err := pause(ctx, time.Since(start)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) recordKindList(ctx context.Context) ([]string, error) {
	rows, err := s.r.QueryContext(ctx, recordKinds)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// pruneCount is Prune's dry run, on the read pool: the writer is never held.
func (s *Store) pruneCount(ctx context.Context, ms, tokenMS int64, res *PruneResult) error {
	for _, c := range []struct {
		dst *int64
		q   string
		cut int64
	}{
		{&res.HookEvents, `SELECT count(*) FROM hook_event WHERE record_id IN (SELECT id FROM record WHERE ts < ?)`, ms},
		{&res.LimitSamples, `SELECT count(*) FROM limit_sample WHERE ts < ?`, ms},
		{&res.WebUsage, `SELECT count(*) FROM web_usage WHERE ts < ?`, ms},
		{&res.TokenRows, `SELECT count(*) FROM token_row WHERE ts < ?`, tokenMS},
		{&res.LimitHits, `SELECT count(*) FROM limit_hit WHERE ts < ?`, ms},
		{&res.AccountLeases, `SELECT count(*) FROM account_lease WHERE ts < ?`, ms},
	} {
		if err := s.r.QueryRowContext(ctx, c.q, c.cut).Scan(c.dst); err != nil {
			return err
		}
	}
	rows, err := s.r.QueryContext(ctx, `SELECT kind, count(*), sum(length(CAST(body AS BLOB))) FROM record WHERE ts < ?
		GROUP BY kind ORDER BY 3 DESC, 1`, ms)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var k RecordKindSize
		if err := rows.Scan(&k.Kind, &k.Count, &k.Bytes); err != nil {
			return err
		}
		res.Records += k.Count
		res.RecordKinds = append(res.RecordKinds, k)
	}
	return rows.Err()
}
