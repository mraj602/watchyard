package status

import (
	"bytes"
	"encoding/json"
	"time"

	"github.com/mraj602/watchyard/internal/hub/state"
	"github.com/mraj602/watchyard/internal/record"
)

// Contexts gives what Adapt gives as each session's ContextPct to a reader that has no use
// for the rest (wy move, at every tick). It is fed the hook_event and limit_sample records
// as they are read, so their reader need not keep them; session lists, a large part of an
// outbox, are read only when a session's answer depends on them.
type Contexts struct {
	first   map[string]stamp // each session's oldest hook event
	samples map[string][]ctxSample
}

type stamp struct {
	ts time.Time
	id string
}

func (a stamp) before(b stamp) bool {
	if !a.ts.Equal(b.ts) {
		return a.ts.Before(b.ts)
	}
	return a.id < b.id
}

type ctxSample struct {
	stamp
	pct *float64
}

// NewContexts returns an empty Contexts.
func NewContexts() *Contexts {
	return &Contexts{first: map[string]stamp{}, samples: map[string][]ctxSample{}}
}

// Add takes a hook_event or limit_sample record; other kinds are ignored.
func (c *Contexts) Add(r *record.Record) {
	if r.Kind != record.KindHookEvent && r.Kind != record.KindLimitSample {
		return
	}
	ts, err := r.Time()
	if err != nil {
		return
	}
	var p struct {
		SessionID string `json:"session_id"`
		Cwd       string `json:"cwd"`
	}
	if json.Unmarshal(r.Payload, &p) != nil && r.Kind == record.KindHookEvent {
		return
	}
	if p.SessionID == "" {
		return
	}
	at := stamp{ts, r.ID}
	if r.Kind == record.KindLimitSample {
		if pct := derivedFloat(r, "context_pct"); pct != nil {
			c.samples[p.SessionID] = append(c.samples[p.SessionID], ctxSample{at, pct})
		}
		return
	}
	if f, ok := c.first[p.SessionID]; ok && !at.before(f) {
		return
	}
	if _, err := state.HookInput(r.ID, ts, r.Payload, nil); err == nil {
		c.first[p.SessionID] = at
	}
}

// Of returns the context percentage of those of the sessions ids that have one. A sample
// counts from the session's first hook event or list on; dir and since name the outbox the
// records came from, for the lists.
func (c *Contexts) Of(dir string, since time.Time, ids []string) map[string]float64 {
	// A session whose newest sample is older than its first hook event, or that has no hook
	// event at all, is known from that sample on only if a list had it before.
	var unsure [][]byte
	need := map[string]bool{}
	for _, id := range ids {
		f, hooked := c.first[id]
		for _, s := range c.samples[id] {
			if !hooked || s.before(f) {
				need[id] = true
			}
		}
		if need[id] {
			q, _ := json.Marshal(id)
			unsure = append(unsure, q)
		}
	}
	if len(need) > 0 {
		c.lists(dir, since, need, unsure)
	}
	out := map[string]float64{}
	for _, id := range ids {
		f, known := c.first[id]
		if !known {
			continue
		}
		var best ctxSample
		for _, s := range c.samples[id] {
			if f.before(s.stamp) && (best.pct == nil || s.ts.After(best.ts) || s.ts.Equal(best.ts) && s.id < best.id) {
				best = s
			}
		}
		if best.pct != nil {
			out[id] = *best.pct
		}
	}
	return out
}

// lists moves the first sight of the sessions in need back to the first session_list that
// had them. quoted are their ids as a line holds them.
func (c *Contexts) lists(dir string, since time.Time, need map[string]bool, quoted [][]byte) {
	kind := []byte(`"kind":"` + record.KindSessionList + `"`)
	// An outbox that cannot be read leaves what the hook events said.
	_ = scan(dir, since, func(line []byte) bool {
		if !bytes.Contains(line[:min(len(line), 300)], kind) {
			return false
		}
		for _, q := range quoted {
			if bytes.Contains(line, q) {
				return true
			}
		}
		return false
	}, func(r *record.Record, ts time.Time) {
		var p struct {
			Sessions []json.RawMessage `json:"sessions"`
		}
		if r.DecodePayload(&p) != nil {
			return
		}
		at := stamp{ts, r.ID}
		for _, raw := range p.Sessions {
			var x struct {
				SessionID string `json:"sessionId"`
				Cwd       string `json:"cwd"`
				Status    string `json:"status"`
			}
			if json.Unmarshal(raw, &x) != nil || !need[x.SessionID] {
				continue
			}
			if f, ok := c.first[x.SessionID]; !ok || at.before(f) {
				c.first[x.SessionID] = at
			}
		}
	})
}
