package ingest

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mraj602/watchyard/internal/hub/store"
	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/record"
)

// providerUsage stores the newest reading, model list and link of a Grok or agy account on
// its seat (record.md 4.14, docs/providers.md). The seat was made by seatOf from the
// envelope ("<provider>:<id>", org "<provider>") and marked with its provider. The reading
// is kept whole on the seat; it never becomes limit_sample rows, so Claude's alerts and
// calibration never see it.
func (t *typer) providerUsage(c *ctx) error {
	var p record.ProviderUsagePayload
	if err := json.Unmarshal(c.r.Payload, &p); err != nil {
		return fmt.Errorf("provider_usage payload: %w", err)
	}
	if err := p.Validate(); err != nil {
		return err
	}
	if c.seat == "" || record.SeatProvider(c.r.Seat) != p.Provider {
		return fmt.Errorf("provider_usage: the seat is not keyed for %s", p.Provider)
	}
	snap := store.ProviderSnapshot{At: c.at}
	if store.ValidOpenURL(p.OpenURL) {
		snap.OpenURL = p.OpenURL
	}
	if r := p.Reading; r != nil {
		if !r.At.IsZero() {
			// Never after the record's own (clamped, record.md 1.6) time: a reading dated in the
			// future would block every later reading of the seat.
			snap.At = min(r.At.UnixMilli(), c.at)
		}
		b, err := json.Marshal(r)
		if err != nil {
			return err
		}
		snap.Reading = b
	}
	if len(p.Models) > 0 {
		b, err := json.Marshal(p.Models)
		if err != nil {
			return err
		}
		snap.Models = b
	}
	changed, err := t.tx.SeatProviderSnapshot(c.seat, snap)
	if err != nil {
		return err
	}
	var looked bool
	// A record typed late must not put an older label back over a newer record's.
	if changed || !t.late {
		if looked, err = t.tx.SeatSlotLook(c.seat, p.Label, strings.ToLower(p.Colour)); err != nil {
			return err
		}
	}
	if changed || looked {
		t.ch.Seats[c.seat] = true
	}
	return nil
}

// jobOutcome stores one job (record.md 4.15). The same record_id with a newer updated_at
// replaces the stored copy; an older or equal one is a no-op, so a resend is harmless. The
// hub folds the effective verdict from the entries itself (jobs.EffectiveVerdict), so it
// agrees with the machine whatever the record says.
func (t *typer) jobOutcome(c *ctx) error {
	var o jobs.Outcome
	if err := json.Unmarshal(c.r.Payload, &o); err != nil {
		return fmt.Errorf("job_outcome payload: %w", err)
	}
	if err := o.Validate(); err != nil {
		return fmt.Errorf("job_outcome: %w", err)
	}
	if o.UpdatedAt.IsZero() {
		return fmt.Errorf("job_outcome: updated_at is missing")
	}
	if len(o.Verdicts) > 100 {
		return fmt.Errorf("job_outcome: %d verdicts, limit is 100", len(o.Verdicts))
	}
	for _, v := range o.Verdicts {
		if err := jobs.ValidVerdictEntry(v.By, v.Verdict); err != nil {
			return fmt.Errorf("job_outcome: %w", err)
		}
	}
	o.Verdict = jobs.EffectiveVerdictOf(o.Source, o.Verdicts)
	changed, err := t.tx.UpsertJobOutcome(store.JobOutcomeRow{Outcome: o, SeatID: c.seat, Machine: c.r.Machine,
		VerdictBy: verdictBy(o)})
	if err != nil {
		return err
	}
	if changed {
		t.ch.Fit = true
	}
	return nil
}

// verdictBy names who decided the effective verdict: "owner" for an override, otherwise
// the newest test or reviewer entry, "" while unknown.
func verdictBy(o jobs.Outcome) string {
	if o.Verdict == jobs.Unknown {
		return ""
	}
	by := ""
	var at int64
	for _, v := range o.Verdicts {
		switch {
		case v.By == jobs.ByOwner && (v.Verdict == jobs.Pass || v.Verdict == jobs.Fail):
			return jobs.ByOwner
		case v.By == jobs.BySelf:
		case by == "" || v.At.UnixMilli() >= at:
			by, at = v.By, v.At.UnixMilli()
		}
	}
	return by
}
