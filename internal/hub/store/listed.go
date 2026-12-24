package store

// session_listed is the session_list records per session (states.md 5.1): a row per listed
// session and, under the empty session id, one per complete list. The ingest package parses
// the records and fills it, at ingest and (ListedStep) for records stored before it.

import (
	"context"
	"fmt"
)

// ListedItem is one session of a session_list record.
type ListedItem struct {
	SessionID, Status string
	StartedAt         int64 // ms, 0 = none
}

// PutListed stores what a session_list record said; a session listed twice keeps its first
// item. Storing a record again changes nothing.
func (tx *Tx) PutListed(recordID string, complete bool, items []ListedItem) error {
	const q = `INSERT OR IGNORE INTO session_listed (session_id, record_id, status, started_at) VALUES (?, ?, ?, ?)`
	if complete {
		if _, err := tx.execPrepared(q, "", recordID, "", 0); err != nil {
			return err
		}
	}
	for _, it := range items {
		if it.SessionID == "" {
			continue
		}
		if _, err := tx.execPrepared(q, it.SessionID, recordID, it.Status, it.StartedAt); err != nil {
			return err
		}
	}
	return nil
}

// ListedDone says whether session_listed covers every session_list record.
func (tx *Tx) ListedDone() (done bool, err error) {
	err = tx.rowPrepared(`SELECT done FROM session_listed_state WHERE id = 1`).Scan(&done)
	return done, err
}

// ListRef is one session_list record as it concerns one session.
type ListRef struct {
	ID               string
	TS               int64
	Listed, Complete bool
	Status           string
	StartedAt        int64
}

// ListsOf returns what the session_list records of one slot with ts >= from said about a
// session, oldest first: those that list it and the complete ones that do not. It is only
// right once ListedDone.
func (tx *Tx) ListsOf(sessionID, machine, slot string, from int64) ([]ListRef, error) {
	rows, err := tx.QueryContext(tx.ctx, `SELECT r.id, r.ts, l.record_id IS NOT NULL, c.record_id IS NOT NULL,
			coalesce(l.status, ''), coalesce(l.started_at, 0)
		FROM record r
		LEFT JOIN session_listed l ON l.session_id = ? AND l.record_id = r.id
		LEFT JOIN session_listed c ON c.session_id = '' AND c.record_id = r.id
		WHERE r.machine_id = ? AND r.kind = 'session_list' AND r.slot = ? AND r.ts >= ?
			AND (l.record_id IS NOT NULL OR c.record_id IS NOT NULL)
		ORDER BY r.ts, r.id`, sessionID, machine, slot, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ListRef
	for rows.Next() {
		var l ListRef
		if err := rows.Scan(&l.ID, &l.TS, &l.Listed, &l.Complete, &l.Status, &l.StartedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ListedStep adds up to n more of the session_list records stored before session_listed, in
// one short write transaction, and says whether all are in. parse reads a record's body; ok
// false leaves the record out. It is safe to stop after any step.
func (s *Store) ListedStep(ctx context.Context, n int, parse func(body []byte) (complete bool, items []ListedItem, ok bool)) (done bool, err error) {
	if err = s.r.QueryRowContext(ctx, `SELECT done FROM session_listed_state WHERE id = 1`).Scan(&done); err != nil || done {
		return done, err
	}
	n = max(n, 1)
	err = s.Write(ctx, func(tx *Tx) error {
		var ts int64
		var id string
		err := tx.queryRow(`SELECT upto_ts, upto_id, done FROM session_listed_state WHERE id = 1`).Scan(&ts, &id, &done)
		if err != nil || done {
			return err
		}
		rows, err := tx.QueryContext(tx.ctx, `SELECT id, ts, body FROM record
			WHERE kind = 'session_list' AND (ts, id) > (?, ?) ORDER BY ts, id LIMIT ?`, ts, id, n)
		if err != nil {
			return err
		}
		refs, err := scanRefs(rows)
		if err != nil {
			return err
		}
		for _, r := range refs {
			if complete, items, ok := parse(r.Body); ok {
				if err := tx.PutListed(r.ID, complete, items); err != nil {
					return err
				}
			}
			ts, id = r.TS, r.ID
		}
		done = len(refs) < n
		_, err = tx.exec(`UPDATE session_listed_state SET upto_ts = ?, upto_id = ?, done = ? WHERE id = 1`, ts, id, done)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("store: session lists: %w", err)
	}
	return done, nil
}
