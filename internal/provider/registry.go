package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Registry holds the providers of one process, in registration order.
type Registry struct {
	mu    sync.Mutex
	order []ID
	byID  map[ID]Provider
}

// Register adds p, replacing a provider with the same ID in place.
func (r *Registry) Register(p Provider) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byID == nil {
		r.byID = map[ID]Provider{}
	}
	if _, ok := r.byID[p.ID()]; !ok {
		r.order = append(r.order, p.ID())
	}
	r.byID[p.ID()] = p
}

// All lists the providers in registration order.
func (r *Registry) All() []Provider {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Provider, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.byID[id])
	}
	return out
}

// Get returns the provider with id.
func (r *Registry) Get(id ID) (Provider, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.byID[id]
	return p, ok
}

// Reset removes every provider (tests).
func (r *Registry) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.order, r.byID = nil, nil
}

var std Registry

// Register adds p to the process registry.
func Register(p Provider) { std.Register(p) }

// All lists the providers of the process registry.
func All() []Provider { return std.All() }

// Get returns a provider of the process registry.
func Get(id ID) (Provider, bool) { return std.Get(id) }

// Reset empties the process registry (tests, and re-registration from new config).
func Reset() { std.Reset() }

// AccountReport is one account with its reading, link and sessions.
type AccountReport struct {
	Account
	OpenURL  string    `json:"open_url"`
	Reading  *Reading  `json:"reading"`
	Sessions []Session `json:"sessions,omitempty"`
}

// Report is everything one provider says about this machine (`wy providers --json`).
type Report struct {
	ID        ID              `json:"id"`
	Enabled   bool            `json:"enabled"`
	Installed bool            `json:"installed"`
	Install   *Install        `json:"install,omitempty"`
	Accounts  []AccountReport `json:"accounts"`
	Models    []Model         `json:"models"`
	Errors    []string        `json:"errors,omitempty"`
}

// GatherOptions select the slower parts of a report.
type GatherOptions struct {
	Models   bool // list models (may run the CLI)
	Usage    bool // read usage
	Sessions bool // list sessions (SessionLister)
	// Timeout bounds the whole report; 0 means 45s.
	Timeout time.Duration
}

// Gather builds the report of p. A disabled provider reports only its id. Failures are
// collected in Errors; Gather itself never fails.
func Gather(ctx context.Context, p Provider, enabled bool, o GatherOptions) Report {
	rep := Report{ID: p.ID(), Enabled: enabled, Accounts: []AccountReport{}, Models: []Model{}}
	if !enabled {
		return rep
	}
	if o.Timeout == 0 {
		o.Timeout = 45 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	in, ok := p.Detect(ctx)
	if !ok {
		return rep
	}
	rep.Installed, rep.Install = true, &in
	accts, err := p.Accounts(ctx)
	if err != nil {
		rep.Errors = append(rep.Errors, "accounts: "+err.Error())
	}
	for _, a := range accts {
		ar := AccountReport{Account: a, OpenURL: p.OpenURL(a, "")}
		if o.Usage {
			if r, err := p.Usage(ctx, a); err != nil {
				rep.Errors = append(rep.Errors, fmt.Sprintf("usage %s: %v", a.Key, err))
			} else {
				ar.Reading = &r
			}
		}
		if sl, ok := p.(SessionLister); ok && o.Sessions {
			ss, err := sl.Sessions(ctx, a)
			if err != nil {
				rep.Errors = append(rep.Errors, fmt.Sprintf("sessions %s: %v", a.Key, err))
			}
			ar.Sessions = ss
		}
		rep.Accounts = append(rep.Accounts, ar)
	}
	if o.Models && len(accts) > 0 {
		ms, err := p.Models(ctx, accts[0])
		switch {
		case errors.Is(err, ErrUnsupported):
		case err != nil:
			rep.Errors = append(rep.Errors, "models: "+err.Error())
		default:
			rep.Models = append(rep.Models, ms...)
		}
	}
	return rep
}

// Summary is the generic account-list text of a reading: each window's used percentage (or
// estimated spend) and reset, else the note.
func Summary(r *Reading) string {
	if r == nil {
		return "usage not read"
	}
	var parts []string
	for _, w := range r.Windows {
		switch {
		case w.UsedPct != nil:
			s := fmt.Sprintf("%s %.0f%%", w.Key, *w.UsedPct)
			if w.ResetsAt != nil {
				s += " resets " + w.ResetsAt.Local().Format("Jan 2 15:04")
			}
			parts = append(parts, s)
		case w.Estimate && w.SpendUSD != nil:
			parts = append(parts, fmt.Sprintf("%s ~$%.2f (estimate)", w.Key, *w.SpendUSD))
		}
	}
	if r.Credits != nil {
		parts = append(parts, fmt.Sprintf("credits %g", *r.Credits))
	}
	if !r.Known && r.Note != "" {
		parts = append(parts, r.Note)
	}
	if len(parts) == 0 {
		return "no usage reading"
	}
	return strings.Join(parts, ", ")
}
