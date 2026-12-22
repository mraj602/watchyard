package record

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/mraj602/watchyard/internal/provider"
)

// KindProviderUsage is one usage reading of an account of another agent CLI (Grok, agy):
// its windows, its model list and its browser link (record.md 4.14, docs/providers.md).
// Claude's usage keeps flowing as limit_sample and web_usage, never as provider_usage.
const KindProviderUsage = "provider_usage"

// KindJobOutcome is one job handed to a provider model and how it was judged (record.md
// 4.15). The payload is a jobs.Outcome; the same record_id with a newer updated_at
// replaces the older copy.
const KindJobOutcome = "job_outcome"

// SeatProviderKey is the seat Extra field naming the provider of a non-Claude seat. A seat
// without it is Claude's.
const SeatProviderKey = "provider"

// Bounds of a provider_usage payload.
const (
	ProviderUsageMaxWindows = 64
	ProviderUsageMaxModels  = 200
	ProviderUsageMaxText    = 4000
)

var providerIDRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// ProviderUsagePayload is the payload of a provider_usage record.
type ProviderUsagePayload struct {
	Provider string `json:"provider"`
	// Account is the machine's key for the account ("default").
	Account string            `json:"account"`
	Label   string            `json:"label,omitempty"`
	Colour  string            `json:"colour,omitempty"` // "#rrggbb" or ""
	Plan    string            `json:"plan,omitempty"`
	OpenURL string            `json:"open_url,omitempty"`
	Reading *provider.Reading `json:"reading,omitempty"`
	Models  []provider.Model  `json:"models,omitempty"`
	Extra   Extra             `json:"-"`
}

type providerUsageAlias ProviderUsagePayload

func (p ProviderUsagePayload) MarshalJSON() ([]byte, error) {
	return marshalWithExtra(providerUsageAlias(p), p.Extra)
}
func (p *ProviderUsagePayload) UnmarshalJSON(b []byte) error {
	var a providerUsageAlias
	if err := unmarshalWithExtra(b, &a, &a.Extra); err != nil {
		return err
	}
	*p = ProviderUsagePayload(a)
	return nil
}

// Validate checks the fields record.md 4.14 requires.
func (p ProviderUsagePayload) Validate() error {
	if !providerIDRe.MatchString(p.Provider) || p.Provider == string(provider.Claude) {
		return fmt.Errorf("provider_usage: bad provider %q", p.Provider)
	}
	for name, v := range map[string]string{"account": p.Account, "label": p.Label, "colour": p.Colour, "plan": p.Plan, "open_url": p.OpenURL} {
		if len(v) > 200 || strings.ContainsAny(v, "\r\n\x00") {
			return fmt.Errorf("provider_usage: bad %s", name)
		}
	}
	if p.Account == "" {
		return fmt.Errorf("provider_usage: account is missing")
	}
	if len(p.Models) > ProviderUsageMaxModels {
		return fmt.Errorf("provider_usage: %d models, limit is %d", len(p.Models), ProviderUsageMaxModels)
	}
	if r := p.Reading; r != nil {
		if len(r.Windows) > ProviderUsageMaxWindows {
			return fmt.Errorf("provider_usage: %d windows, limit is %d", len(r.Windows), ProviderUsageMaxWindows)
		}
		if len(r.Raw) > ProviderUsageMaxText || len(r.Note) > ProviderUsageMaxText {
			return fmt.Errorf("provider_usage: raw or note over %d bytes", ProviderUsageMaxText)
		}
		for _, w := range r.Windows {
			if w.Key == "" || len(w.Key) > 100 {
				return fmt.Errorf("provider_usage: bad window key")
			}
			if len(w.Label) > 200 || strings.ContainsAny(w.Label, "\r\n\x00") {
				return fmt.Errorf("provider_usage: bad window label")
			}
		}
	}
	return nil
}

// ProviderSeat is the envelope seat of a non-Claude account: account "<provider>:<stable
// id>", org "<provider>", and the provider in the seat's Extra.
func ProviderSeat(p, stableID string) *Seat {
	b, _ := json.Marshal(p)
	return &Seat{Account: p + ":" + stableID, Org: p, Extra: Extra{SeatProviderKey: b}}
}

// SeatProvider returns the provider a seat names: its Extra "provider" when the account
// and org are keyed for it ("<provider>:..." and "<provider>"), otherwise "claude".
func SeatProvider(s *Seat) string {
	if s == nil {
		return string(provider.Claude)
	}
	var p string
	if raw, ok := s.Extra[SeatProviderKey]; !ok || json.Unmarshal(raw, &p) != nil || !providerIDRe.MatchString(p) {
		return string(provider.Claude)
	}
	if p == string(provider.Claude) || s.Org != p || !strings.HasPrefix(s.Account, p+":") {
		return string(provider.Claude)
	}
	return p
}

// NewProviderUsage builds a provider_usage record for seat (see ProviderSeat). It has no
// slot and no terminal.
func NewProviderUsage(m Meta, seat *Seat, p ProviderUsagePayload) (*Record, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	if SeatProvider(seat) != p.Provider {
		return nil, fmt.Errorf("provider_usage: the seat is not keyed for %s", p.Provider)
	}
	m.Seat, m.Slot, m.Term = seat, "", nil
	r := New(KindProviderUsage, m)
	return r, r.SetPayload(p)
}

// NewJobOutcome builds a job_outcome record from an encoded outcome (jobs.Outcome; this
// package cannot import jobs). It has no seat, slot or terminal.
func NewJobOutcome(m Meta, outcome json.RawMessage) (*Record, error) {
	if !json.Valid(outcome) {
		return nil, fmt.Errorf("job_outcome: payload is not JSON")
	}
	m.Seat, m.Slot, m.Term = nil, "", nil
	r := New(KindJobOutcome, m)
	r.Payload = append(json.RawMessage(nil), outcome...)
	return r, nil
}
