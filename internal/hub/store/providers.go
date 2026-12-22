package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/jobs"
)

// ProviderClaude is seat.provider of every Claude seat (and of every seat made before v26).
const ProviderClaude = "claude"

// SetSeatProvider marks a seat as a login of another agent CLI (docs/providers.md). The
// record's seat was checked to be keyed for that provider ("<provider>:<id>", org
// "<provider>"), so a Claude seat is never relabelled.
func (tx *Tx) SetSeatProvider(seatID, provider string) error {
	if provider == "" || provider == ProviderClaude {
		return nil
	}
	_, err := tx.exec(`UPDATE seat SET provider = ? WHERE id = ? AND provider <> ?`, provider, seatID, provider)
	return err
}

// ProviderSnapshot is the newest provider_usage of a non-Claude seat.
type ProviderSnapshot struct {
	OpenURL string          // "" keeps the stored link
	Models  json.RawMessage // nil keeps the stored list
	Reading json.RawMessage // nil keeps the stored reading
	At      int64           // reading time (ms)
}

// SeatProviderSnapshot stores p on the seat unless the seat already holds a newer one. It
// reports whether anything was stored.
func (tx *Tx) SeatProviderSnapshot(seatID string, p ProviderSnapshot) (bool, error) {
	res, err := tx.exec(`UPDATE seat SET open_url = coalesce(?, open_url), models_json = coalesce(?, models_json),
		reading_json = coalesce(?, reading_json), reading_at = ?
		WHERE id = ? AND (reading_at IS NULL OR reading_at <= ?)`,
		nullStr(p.OpenURL), nullRaw(p.Models), nullRaw(p.Reading), p.At, seatID, p.At)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func nullRaw(b json.RawMessage) any {
	if len(b) == 0 {
		return nil
	}
	return string(b)
}

// JobOutcomeRow is one job_outcome to store: the outcome as sent, the effective verdict the
// hub folded from its entries and who decided it.
type JobOutcomeRow struct {
	Outcome   jobs.Outcome
	SeatID    string
	Machine   string
	VerdictBy string
}

// UpsertJobOutcome stores o unless a copy with the same record_id and the same or a newer
// updated_at is stored already (a resend is a no-op). It reports whether the row changed.
func (tx *Tx) UpsertJobOutcome(r JobOutcomeRow) (bool, error) {
	o := r.Outcome
	verdicts := o.Verdicts
	if verdicts == nil {
		verdicts = []jobs.VerdictEntry{}
	}
	vj, err := json.Marshal(verdicts)
	if err != nil {
		return false, err
	}
	var cost, quota any
	if o.CostUSD != nil {
		cost = *o.CostUSD
	}
	if o.QuotaPct != nil {
		quota = *o.QuotaPct
	}
	est := 0
	if o.QuotaEst {
		est = 1
	}
	res, err := tx.exec(`INSERT INTO job_outcome (record_id, seat_id, machine_id, provider, account, model, effort,
		task_kind, source, job_ref, bench_task, verdict, verdict_by, verdicts_json, tokens_in, tokens_out, tokens_cached,
		tokens_thinking, cost_usd, quota_pct, quota_est, duration_ms, started_at, updated_at, received_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(record_id) DO UPDATE SET seat_id = coalesce(excluded.seat_id, job_outcome.seat_id),
		  machine_id = excluded.machine_id, provider = excluded.provider, account = excluded.account,
		  model = excluded.model, effort = excluded.effort, task_kind = excluded.task_kind, source = excluded.source,
		  job_ref = excluded.job_ref, bench_task = excluded.bench_task, verdict = excluded.verdict,
		  verdict_by = excluded.verdict_by, verdicts_json = excluded.verdicts_json, tokens_in = excluded.tokens_in,
		  tokens_out = excluded.tokens_out, tokens_cached = excluded.tokens_cached,
		  tokens_thinking = excluded.tokens_thinking, cost_usd = excluded.cost_usd, quota_pct = excluded.quota_pct,
		  quota_est = excluded.quota_est, duration_ms = excluded.duration_ms, started_at = excluded.started_at,
		  updated_at = excluded.updated_at, received_at = excluded.received_at
		WHERE excluded.updated_at > job_outcome.updated_at`,
		o.RecordID, nullStr(r.SeatID), r.Machine, o.Provider, o.Account, o.Model, o.Effort, o.TaskKind, o.Source,
		o.JobRef, o.BenchTask, o.Verdict, nullStr(r.VerdictBy), string(vj), o.TokensIn, o.TokensOut, o.TokensCached,
		o.TokensThinking, cost, quota, est, o.DurationMS, o.StartedAt.UnixMilli(), o.UpdatedAt.UnixMilli(), tx.NowMS())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// JobOutcomeFilter narrows JobOutcomes; empty fields match everything.
type JobOutcomeFilter struct {
	Provider, TaskKind string
	Since              time.Time // started after
}

// JobOutcomes returns the stored job outcomes started after f.Since, oldest first, in the
// shape jobs.Measure folds (Verdict is the hub's effective verdict).
func (s *Store) JobOutcomes(ctx context.Context, f JobOutcomeFilter) ([]jobs.Outcome, error) {
	q := `SELECT record_id, machine_id, provider, account, model, effort, task_kind, source, job_ref, bench_task,
		verdict, verdicts_json, tokens_in, tokens_out, tokens_cached, tokens_thinking, cost_usd, quota_pct, quota_est,
		duration_ms, started_at, updated_at FROM job_outcome WHERE started_at > ?`
	args := []any{f.Since.UnixMilli()}
	if f.Provider != "" {
		q += ` AND provider = ?`
		args = append(args, f.Provider)
	}
	if f.TaskKind != "" {
		q += ` AND task_kind = ?`
		args = append(args, f.TaskKind)
	}
	rows, err := s.r.QueryContext(ctx, q+` ORDER BY started_at, record_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []jobs.Outcome{}
	for rows.Next() {
		var o jobs.Outcome
		var vj string
		var cost, quota sql.NullFloat64
		var est int
		var started, updated int64
		if err := rows.Scan(&o.RecordID, &o.Machine, &o.Provider, &o.Account, &o.Model, &o.Effort, &o.TaskKind,
			&o.Source, &o.JobRef, &o.BenchTask, &o.Verdict, &vj, &o.TokensIn, &o.TokensOut, &o.TokensCached,
			&o.TokensThinking, &cost, &quota, &est, &o.DurationMS, &started, &updated); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(vj), &o.Verdicts)
		o.CostUSD, o.QuotaPct, o.QuotaEst = nf(cost), nf(quota), est == 1
		o.StartedAt, o.UpdatedAt = time.UnixMilli(started).UTC(), time.UnixMilli(updated).UTC()
		o.Schema = jobs.Schema
		out = append(out, o)
	}
	return out, rows.Err()
}

// ValidOpenURL reports whether u may be stored as a seat's open_url: an absolute https URL
// with a host and no user info, at most 500 bytes (docs/providers.md). Anything else is
// dropped, so the web UI never links to another scheme.
func ValidOpenURL(u string) bool {
	if u == "" || len(u) > 500 || strings.ContainsAny(u, " \t\r\n\x00\"'<>") {
		return false
	}
	p, err := url.Parse(u)
	return err == nil && p.Scheme == "https" && p.Host != "" && p.User == nil && p.Opaque == ""
}

// SeatReading returns a seat's provider and, for a non-Claude seat, its newest stored
// reading (nil if none).
func (s *Store) SeatReading(ctx context.Context, seatID string) (string, json.RawMessage, error) {
	var p string
	var reading sql.NullString
	err := s.r.QueryRowContext(ctx, `SELECT provider, reading_json FROM seat WHERE id = ?`, seatID).Scan(&p, &reading)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	if err != nil || !reading.Valid {
		return p, nil, err
	}
	return p, json.RawMessage(reading.String), nil
}
