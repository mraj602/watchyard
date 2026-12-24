// Package jobs is the local job outcome store: one record per piece of work handed to a
// provider model (a lane job or a bench task), with its usage and the verdicts given on
// it. It lives in <state>/jobs/outcomes.jsonl, append-only, written under
// <state>/jobs/outcomes.lock. Each line is either a full snapshot of a record
// (kind "outcome") or one verdict entry (kind "verdict"); reading folds them: the newest
// snapshot of a record id wins and verdicts attach to it. Slice 3 uploads a record to the
// hub as job_outcome with the same record_id; a newer updated_at replaces an older one.
package jobs

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/record"
)

// Schema is the version of an Outcome as written and uploaded.
const Schema = 1

// Sources of a job.
const (
	SourceLane  = "lane"
	SourceBench = "bench"
)

// Verdict values.
const (
	Pass    = "pass"
	Fail    = "fail"
	Partial = "partial"
	Unknown = "unknown"
)

// Verdict givers (VerdictEntry.By): "test", "reviewer:<handle>", "owner", "self".
const (
	ByTest     = "test"
	ByOwner    = "owner"
	BySelf     = "self"
	ReviewerBy = "reviewer:"
)

// Outcome is one job record: what ran, on what, what it used, and how it was judged.
// Unknown numbers are null (cost_usd, quota_pct) or 0 (tokens, duration).
type Outcome struct {
	Schema   int    `json:"schema"`
	RecordID string `json:"record_id"`
	Machine  string `json:"machine"`
	Provider string `json:"provider"`
	Account  string `json:"account"`
	Model    string `json:"model"`
	Effort   string `json:"effort"`
	TaskKind string `json:"task_kind"`
	// Source is "lane" (real work) or "bench" (a benchmark task).
	Source    string `json:"source"`
	JobRef    string `json:"job_ref"`
	BenchTask string `json:"bench_task"`

	TokensIn       int64 `json:"tokens_in"`
	TokensOut      int64 `json:"tokens_out"`
	TokensCached   int64 `json:"tokens_cached"`
	TokensThinking int64 `json:"tokens_thinking"`
	// CostUSD is what the provider reported the job cost; null when it reports none.
	CostUSD *float64 `json:"cost_usd"`
	// QuotaPct is the plan quota the job used, in percentage points; QuotaEst says it is an
	// estimate (a before/after difference other work may have moved).
	QuotaPct   *float64 `json:"quota_pct"`
	QuotaEst   bool     `json:"quota_est"`
	DurationMS int64    `json:"duration_ms"`

	StartedAt time.Time `json:"started_at"`
	UpdatedAt time.Time `json:"updated_at"`

	// Verdicts are the entries given so far, the latest per giver, oldest first. They are
	// stored as their own lines; a snapshot line never carries them.
	Verdicts []VerdictEntry `json:"verdicts"`
	// Verdict is the effective verdict of Verdicts (EffectiveVerdict).
	Verdict string `json:"verdict"`
}

// VerdictEntry is one judgement of a job.
type VerdictEntry struct {
	By      string    `json:"by"`
	Verdict string    `json:"verdict"`
	At      time.Time `json:"at"`
}

// line is one line of outcomes.jsonl.
type line struct {
	Kind     string        `json:"kind"`
	Outcome  *Outcome      `json:"outcome,omitempty"`
	RecordID string        `json:"record_id,omitempty"`
	Verdict  *VerdictEntry `json:"verdict,omitempty"`
}

const (
	lineOutcome = "outcome"
	lineVerdict = "verdict"
)

var (
	// IDRe is a record id: a ULID from NewID, or a caller's id such as $WY_JOB_ID.
	IDRe       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{7,63}$`)
	reviewerRe = regexp.MustCompile(`^reviewer:[A-Za-z0-9][A-Za-z0-9._@-]{0,63}$`)
)

// NewID returns a new record id (a ULID: sortable by creation time, unique).
func NewID(t time.Time) string { return record.NewID(t) }

// Store is the outcome file of one state folder.
type Store struct {
	Dir string
	Now func() time.Time
}

// Open returns the store of state folder stateDir (<state>/jobs); nothing is created
// until the first write.
func Open(stateDir string) *Store {
	return &Store{Dir: filepath.Join(stateDir, "jobs"), Now: time.Now}
}

func (s *Store) path() string     { return filepath.Join(s.Dir, "outcomes.jsonl") }
func (s *Store) lockPath() string { return filepath.Join(s.Dir, "outcomes.lock") }

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// ErrNotFound is returned for a record id the store has no record of.
var ErrNotFound = errors.New("no job with that id")

// Record appends a new record. An empty RecordID gets a new one; StartedAt defaults to
// now and UpdatedAt is set to now. A record id already in the store is an error (use
// Update). It returns the record as stored.
func (s *Store) Record(o Outcome) (Outcome, error) {
	now := s.now()
	if o.RecordID == "" {
		o.RecordID = NewID(now)
	}
	if o.StartedAt.IsZero() {
		o.StartedAt = now
	}
	o.Schema = Schema
	o.UpdatedAt = now
	o.Verdicts, o.Verdict = nil, ""
	if err := o.Validate(); err != nil {
		return Outcome{}, err
	}
	var out Outcome
	err := s.locked(func(all map[string]*Outcome) error {
		if _, dup := all[o.RecordID]; dup {
			return fmt.Errorf("job %s is already recorded", o.RecordID)
		}
		if err := s.append(line{Kind: lineOutcome, Outcome: &o}); err != nil {
			return err
		}
		out = o
		out.Verdict = Unknown
		return nil
	})
	return out, err
}

// Update changes a stored record with fn and appends the new snapshot (UpdatedAt = now,
// strictly later than the previous one). fn must not change RecordID.
func (s *Store) Update(id string, fn func(*Outcome) error) (Outcome, error) {
	var out Outcome
	err := s.locked(func(all map[string]*Outcome) error {
		cur, ok := all[id]
		if !ok {
			return fmt.Errorf("%w: %s", ErrNotFound, id)
		}
		o := *cur
		verdicts := o.Verdicts
		if err := fn(&o); err != nil {
			return err
		}
		if o.RecordID != id {
			return fmt.Errorf("a job's record id cannot change")
		}
		o.Schema = Schema
		o.UpdatedAt = later(s.now(), cur.UpdatedAt)
		if err := o.Validate(); err != nil {
			return err
		}
		snap := o
		snap.Verdicts, snap.Verdict = nil, ""
		if err := s.append(line{Kind: lineOutcome, Outcome: &snap}); err != nil {
			return err
		}
		o.Verdicts = verdicts
		o.Verdict = EffectiveVerdictOf(o.Source, verdicts)
		out = o
		return nil
	})
	return out, err
}

// AddVerdict appends a verdict entry to record id and returns the record with it.
func (s *Store) AddVerdict(id string, e VerdictEntry) (Outcome, error) {
	if err := ValidVerdictEntry(e.By, e.Verdict); err != nil {
		return Outcome{}, err
	}
	var out Outcome
	err := s.locked(func(all map[string]*Outcome) error {
		cur, ok := all[id]
		if !ok {
			return fmt.Errorf("%w: %s", ErrNotFound, id)
		}
		e.At = later(s.now(), cur.UpdatedAt)
		if err := s.append(line{Kind: lineVerdict, RecordID: id, Verdict: &e}); err != nil {
			return err
		}
		o := *cur
		addVerdict(&o, e)
		out = o
		return nil
	})
	return out, err
}

// Get returns record id.
func (s *Store) Get(id string) (Outcome, error) {
	all, err := s.read()
	if err != nil {
		return Outcome{}, err
	}
	o, ok := all[id]
	if !ok {
		return Outcome{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return *o, nil
}

// List returns every record, oldest start first (record id breaks ties).
func (s *Store) List() ([]Outcome, error) {
	all, err := s.read()
	if err != nil {
		return nil, err
	}
	out := make([]Outcome, 0, len(all))
	for _, o := range all {
		out = append(out, *o)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].StartedAt.Equal(out[j].StartedAt) {
			return out[i].StartedAt.Before(out[j].StartedAt)
		}
		return out[i].RecordID < out[j].RecordID
	})
	return out, nil
}

// locked runs fn under the store lock with the current records.
func (s *Store) locked(fn func(map[string]*Outcome) error) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	unlock, err := lock(s.lockPath())
	if err != nil {
		return fmt.Errorf("lock job store: %w", err)
	}
	defer unlock()
	all, err := s.read()
	if err != nil {
		return err
	}
	return fn(all)
}

// append writes one line with a single write on an O_APPEND file.
func (s *Store) append(l line) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(s.path(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// read folds the file into records. A line that does not parse (a torn last write) is
// skipped; a verdict for an unknown record is kept until its record appears.
func (s *Store) read() (map[string]*Outcome, error) {
	all := map[string]*Outcome{}
	b, err := os.ReadFile(s.path())
	if errors.Is(err, os.ErrNotExist) {
		return all, nil
	}
	if err != nil {
		return nil, err
	}
	pending := map[string][]VerdictEntry{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		raw := bytes.TrimSpace(sc.Bytes())
		if len(raw) == 0 {
			continue
		}
		var l line
		if json.Unmarshal(raw, &l) != nil {
			continue
		}
		switch {
		case l.Kind == lineOutcome && l.Outcome != nil && l.Outcome.RecordID != "":
			o := *l.Outcome
			prev, ok := all[o.RecordID]
			if ok && o.UpdatedAt.Before(prev.UpdatedAt) {
				continue
			}
			o.Verdicts, o.Verdict = nil, Unknown
			if ok {
				o.Verdicts = prev.Verdicts
				o.Verdict = prev.Verdict
				if prev.UpdatedAt.After(o.UpdatedAt) {
					o.UpdatedAt = prev.UpdatedAt
				}
			}
			all[o.RecordID] = &o
			for _, e := range pending[o.RecordID] {
				addVerdict(&o, e)
			}
			delete(pending, o.RecordID)
		case l.Kind == lineVerdict && l.Verdict != nil && l.RecordID != "":
			if o, ok := all[l.RecordID]; ok {
				addVerdict(o, *l.Verdict)
			} else {
				pending[l.RecordID] = append(pending[l.RecordID], *l.Verdict)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", s.path(), err)
	}
	return all, nil
}

// addVerdict keeps the latest entry per giver and recomputes the effective verdict; a
// verdict moves UpdatedAt forward so an upload replaces the older copy.
func addVerdict(o *Outcome, e VerdictEntry) {
	kept := o.Verdicts[:0:0]
	for _, v := range o.Verdicts {
		if v.By != e.By {
			kept = append(kept, v)
		}
	}
	o.Verdicts = append(kept, e)
	o.Verdict = EffectiveVerdictOf(o.Source, o.Verdicts)
	if e.At.After(o.UpdatedAt) {
		o.UpdatedAt = e.At
	}
}

// later returns t, or just after prev when t is not after it.
func later(t, prev time.Time) time.Time {
	if t.After(prev) {
		return t
	}
	return prev.Add(time.Millisecond)
}

// ValidVerdictEntry checks a giver and a verdict. The owner may only say pass or fail
// (an override); everyone else may also say partial.
func ValidVerdictEntry(by, v string) error {
	switch {
	case by == ByTest, by == BySelf, by == ByOwner, reviewerRe.MatchString(by):
	default:
		return fmt.Errorf("verdict by %q: want test, reviewer:<handle>, owner or self", by)
	}
	switch v {
	case Pass, Fail:
		return nil
	case Partial:
		if by != ByOwner {
			return nil
		}
		return fmt.Errorf("an owner override is pass or fail")
	}
	return fmt.Errorf("verdict %q: want pass, fail or partial", v)
}

// Validate checks a record before it is written.
func (o Outcome) Validate() error {
	if !IDRe.MatchString(o.RecordID) {
		return fmt.Errorf("record id %q: want 8-64 letters, digits, _ or -", o.RecordID)
	}
	switch o.Provider {
	case "claude", "grok", "agy", "codex":
	default:
		return fmt.Errorf("provider %q: want claude, grok, agy or codex", o.Provider)
	}
	switch o.Source {
	case SourceLane, SourceBench:
	default:
		return fmt.Errorf("source %q: want lane or bench", o.Source)
	}
	for name, v := range map[string]string{"machine": o.Machine, "account": o.Account, "model": o.Model,
		"effort": o.Effort, "task_kind": o.TaskKind, "job_ref": o.JobRef, "bench_task": o.BenchTask} {
		if len(v) > 200 || strings.ContainsAny(v, "\r\n\x00") {
			return fmt.Errorf("%s: at most 200 characters on one line", name)
		}
	}
	for name, v := range map[string]int64{"tokens_in": o.TokensIn, "tokens_out": o.TokensOut,
		"tokens_cached": o.TokensCached, "tokens_thinking": o.TokensThinking, "duration_ms": o.DurationMS} {
		if v < 0 {
			return fmt.Errorf("%s: cannot be negative", name)
		}
	}
	for name, v := range map[string]*float64{"cost_usd": o.CostUSD, "quota_pct": o.QuotaPct} {
		if v != nil && (*v < 0 || math.IsNaN(*v) || math.IsInf(*v, 0)) {
			return fmt.Errorf("%s: want a number, 0 or more", name)
		}
	}
	if o.StartedAt.IsZero() {
		return fmt.Errorf("started_at is missing")
	}
	return nil
}
