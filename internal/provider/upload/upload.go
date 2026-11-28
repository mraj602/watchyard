// Package upload queues the provider records `wy tick` sends the hub (record.md 4.14,
// 4.15; docs/providers.md): provider_usage for each signed-in account of another agent CLI
// (Grok, agy) and job_outcome for each job outcome the hub has not had in its newest form.
// Claude's usage is never sent here: it keeps flowing as limit_sample and web_usage.
//
// What was sent is kept in <state>/provider-upload.json, so a resend happens only when a
// reading changed (or UsageEvery passed) and when an outcome's updated_at moved on.
package upload

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mraj602/watchyard/internal/atomicfile"
	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/outbox"
	"github.com/mraj602/watchyard/internal/provider"
	"github.com/mraj602/watchyard/internal/record"
)

// File is the sent-state file in the state folder.
const File = "provider-upload.json"

// UsageEvery is how often an unchanged reading is sent again, so the hub's reading_at stays
// fresh.
const UsageEvery = 30 * time.Minute

// JobsPerRun bounds the job_outcome records one run queues; the rest go next run.
const JobsPerRun = 500

// Options are what Usage and Jobs need.
type Options struct {
	StateDir  string // <state>
	OutboxDir string // <state>/outbox
	MachineID string
	Client    string // "wy/<version>"
	Fsync     bool
	Now       time.Time
}

type sentUsage struct {
	Key string    `json:"key"`
	At  time.Time `json:"at"`
}

type state struct {
	Usage map[string]sentUsage `json:"usage"` // seat account -> last sent reading
	Jobs  map[string]time.Time `json:"jobs"`  // record_id -> updated_at sent
}

func (o Options) load() state {
	st := state{Usage: map[string]sentUsage{}, Jobs: map[string]time.Time{}}
	if b, err := os.ReadFile(filepath.Join(o.StateDir, File)); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	if st.Usage == nil {
		st.Usage = map[string]sentUsage{}
	}
	if st.Jobs == nil {
		st.Jobs = map[string]time.Time{}
	}
	return st
}

func (o Options) save(st state) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(o.StateDir, File), append(b, '\n'), 0o600)
}

func (o Options) outbox() *outbox.Outbox {
	ob := outbox.New(o.OutboxDir)
	ob.NoFsync = !o.Fsync
	return ob
}

func (o Options) check() error {
	if o.StateDir == "" || o.OutboxDir == "" || o.MachineID == "" {
		return errors.New("upload: state folder, outbox or machine id missing")
	}
	return nil
}

// StableID is the seat id of a non-Claude account: a hash of its provider user id, of its
// email, or (neither known) of this machine and its key. Hashing keeps the email out of
// the seat's account and gives every machine the same seat for the same login.
func StableID(machine string, a provider.Account) string {
	var src, tag string
	switch {
	case a.UserID != "":
		tag, src = "u", "user:"+a.UserID
	case a.Email != "":
		tag, src = "e", "email:"+strings.ToLower(strings.TrimSpace(a.Email))
	default:
		tag, src = "m", "machine:"+machine+":"+a.Key
	}
	sum := sha256.Sum256([]byte(string(a.Provider) + "\x00" + src))
	return tag + hex.EncodeToString(sum[:8])
}

// Payload is the provider_usage payload of one account of rep.
func Payload(rep provider.Report, a provider.AccountReport) record.ProviderUsagePayload {
	return record.ProviderUsagePayload{Provider: string(rep.ID), Account: a.Key, Label: a.Label, Colour: a.Colour,
		Plan: a.Plan, OpenURL: a.OpenURL, Reading: a.Reading, Models: rep.Models}
}

// usageKey is what decides a resend: the payload without the reading's time.
func usageKey(p record.ProviderUsagePayload) string {
	if p.Reading != nil {
		r := *p.Reading
		r.At = time.Time{}
		p.Reading = &r
	}
	b, _ := json.Marshal(p)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Usage queues a provider_usage record for each signed-in account of every enabled,
// installed provider in reps other than Claude, when its reading changed or UsageEvery
// passed. It returns how many it queued.
func Usage(o Options, reps []provider.Report) (int, error) {
	if err := o.check(); err != nil {
		return 0, err
	}
	st := o.load()
	ob := o.outbox()
	n := 0
	var first error
	for _, rep := range reps {
		if rep.ID == provider.Claude || !rep.Enabled || !rep.Installed {
			continue
		}
		for _, a := range rep.Accounts {
			if !a.SignedIn || (a.Reading == nil && len(rep.Models) == 0) {
				continue
			}
			p := Payload(rep, a)
			if p.Account == "" {
				p.Account = "default"
			}
			if r := p.Reading; r != nil {
				c := *r
				c.Raw, c.Note = cut(c.Raw), cut(c.Note)
				if len(c.Windows) > record.ProviderUsageMaxWindows {
					c.Windows = c.Windows[:record.ProviderUsageMaxWindows]
				}
				p.Reading = &c
			}
			if len(p.Models) > record.ProviderUsageMaxModels {
				p.Models = p.Models[:record.ProviderUsageMaxModels]
			}
			seat := record.ProviderSeat(string(rep.ID), StableID(o.MachineID, a.Account))
			key := usageKey(p)
			if last, ok := st.Usage[seat.Account]; ok && last.Key == key && o.Now.Sub(last.At) < UsageEvery && !last.At.After(o.Now) {
				continue
			}
			r, err := record.NewProviderUsage(record.Meta{Machine: o.MachineID, Client: o.Client, Now: o.Now}, seat, p)
			if err == nil {
				_, err = ob.Append(r)
			}
			if err != nil {
				if first == nil {
					first = err
				}
				continue
			}
			st.Usage[seat.Account] = sentUsage{Key: key, At: o.Now}
			n++
		}
	}
	if n > 0 {
		if err := o.save(st); err != nil && first == nil {
			first = err
		}
	}
	return n, first
}

// Jobs queues a job_outcome record for each outcome whose updated_at is newer than the copy
// last sent (at most JobsPerRun a run). Each record carries the whole outcome with its
// verdict entries, so the hub folds the same effective verdict.
func Jobs(o Options, outcomes []jobs.Outcome) (int, error) {
	if err := o.check(); err != nil {
		return 0, err
	}
	st := o.load()
	ob := o.outbox()
	n := 0
	var first error
	for _, oc := range outcomes {
		if n >= JobsPerRun {
			break
		}
		if oc.RecordID == "" || oc.UpdatedAt.IsZero() {
			continue
		}
		if sent, ok := st.Jobs[oc.RecordID]; ok && !oc.UpdatedAt.After(sent) {
			continue
		}
		r, err := JobRecord(record.Meta{Machine: o.MachineID, Client: o.Client, Now: o.Now}, oc)
		if err == nil {
			_, err = ob.Append(r)
		}
		if err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		st.Jobs[oc.RecordID] = oc.UpdatedAt
		n++
	}
	if n > 0 {
		if err := o.save(st); err != nil && first == nil {
			first = err
		}
	}
	return n, first
}

// JobRecord is the job_outcome record of oc (record.md 4.15).
func JobRecord(m record.Meta, oc jobs.Outcome) (*record.Record, error) {
	if err := oc.Validate(); err != nil {
		return nil, err
	}
	if oc.Schema == 0 {
		oc.Schema = jobs.Schema
	}
	if oc.Verdicts == nil {
		oc.Verdicts = []jobs.VerdictEntry{}
	}
	b, err := json.Marshal(oc)
	if err != nil {
		return nil, err
	}
	return record.NewJobOutcome(m, b)
}

// cut shortens s to record.ProviderUsageMaxText bytes on a rune boundary.
func cut(s string) string {
	if len(s) <= record.ProviderUsageMaxText {
		return s
	}
	s = s[:record.ProviderUsageMaxText]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}
