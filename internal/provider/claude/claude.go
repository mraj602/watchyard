// Package claude is the provider adapter for Claude Code. It adds no network calls: the
// accounts are the config folders setup detection already finds, the usage is the newest
// status-line reading in this machine's outbox (what `wy account next` reads), and the
// account uuid comes from the oauthAccount key of the folder's .claude.json.
package claude

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/claudecli"
	"github.com/mraj602/watchyard/internal/identity"
	"github.com/mraj602/watchyard/internal/picker"
	"github.com/mraj602/watchyard/internal/provider"
	"github.com/mraj602/watchyard/internal/setup/model"
)

// DefaultOpenURL is the account link when config sets none.
const DefaultOpenURL = "https://claude.ai"

// NoSample is the note of a reading with no status-line sample in the last 7 days.
const NoSample = "no status-line reading in the last 7 days (run a session in this folder)"

// Provider is the Claude Code adapter.
type Provider struct {
	Bin      string // claude binary; "" means not installed
	StateDir string // wy state folder (outbox)
	OpenBase string // "" is DefaultOpenURL
	Machine  string
	// Folders returns this machine's config folders (setup detection).
	Folders func(ctx context.Context) ([]model.Folder, error)
	// Labels and Colours override per folder (config providers.claude.accounts.<folder>).
	Labels, Colours map[string]string
	// Version replaces `claude --version` (tests); nil runs claudecli.
	Version func(ctx context.Context, bin string) string
	Now     func() time.Time
}

var _ provider.Provider = (*Provider)(nil)

// ID implements provider.Provider.
func (p *Provider) ID() provider.ID { return provider.Claude }

func (p *Provider) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// Detect implements provider.Provider.
func (p *Provider) Detect(ctx context.Context) (provider.Install, bool) {
	if p.Bin == "" {
		return provider.Install{}, false
	}
	in := provider.Install{Bin: p.Bin}
	if p.Version != nil {
		in.Version = p.Version(ctx, p.Bin)
	} else if v, err := claudecli.NewExec(p.Bin).Version(ctx); err == nil {
		in.Version = v.Version
	}
	return in, true
}

// Accounts implements provider.Provider: one account per config folder, keyed by the folder.
func (p *Provider) Accounts(ctx context.Context) ([]provider.Account, error) {
	if p.Folders == nil {
		return nil, nil
	}
	fs, err := p.Folders(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]provider.Account, 0, len(fs))
	for _, f := range fs {
		if f.New {
			continue
		}
		a := provider.Account{Provider: provider.Claude, Key: f.Folder, Label: f.Label, Colour: f.Colour,
			Machine: p.Machine, Email: f.Email, Plan: f.Plan, SignedIn: f.LoggedIn}
		if a.Label == "" {
			a.Label = strings.TrimPrefix(filepath.Base(f.Folder), ".")
		}
		if v := p.Labels[f.Folder]; v != "" {
			a.Label = v
		}
		if v := p.Colours[f.Folder]; v != "" {
			a.Colour = v
		}
		if f.StateFile != "" {
			if o, err := identity.ReadOAuth(identity.OSFS{}, f.StateFile); err == nil && o != nil {
				a.UserID = o.AccountUUID
			}
		}
		if f.AuthError != "" {
			a.AuthNote = f.AuthError
		}
		if f.Dir != "" && !f.Default {
			a.Env = []string{"CLAUDE_CONFIG_DIR=" + f.Dir}
		}
		out = append(out, a)
	}
	return out, nil
}

// Usage implements provider.Provider: the newest status-line sample of the account's seat
// (or of its folder when the seat is unknown), as the picker matches them.
func (p *Provider) Usage(ctx context.Context, a provider.Account) (provider.Reading, error) {
	now := p.now()
	r := provider.Reading{Source: provider.SourceStatusline, At: now, Windows: []provider.Window{}}
	if p.StateDir == "" {
		r.Note = NoSample
		return r, nil
	}
	ob, err := picker.ReadOutbox(filepath.Join(p.StateDir, "outbox"), now.Add(-7*24*time.Hour), false)
	if err != nil {
		return r, err
	}
	return FromSamples(a, ob.Samples, now), nil
}

// FromSamples is the reading of a from local status-line samples (oldest first).
func FromSamples(a provider.Account, samples []picker.LocalSample, now time.Time) provider.Reading {
	r := provider.Reading{Source: provider.SourceStatusline, At: now, Windows: []provider.Window{}}
	var newest *picker.LocalSample
	for i := range samples {
		s := samples[i]
		if !mine(a, s) {
			continue
		}
		if newest == nil || !s.At.Before(newest.At) {
			newest = &samples[i]
		}
	}
	if newest == nil {
		r.Note = NoSample
		return r
	}
	r.Known, r.At = true, newest.At
	add := func(key, span string, pct *float64, reset *time.Time) {
		if pct == nil {
			return
		}
		v := *pct
		r.Windows = append(r.Windows, provider.Window{Key: key, Span: span, UsedPct: &v, ResetsAt: reset})
	}
	add("five_hour", "5h", newest.Five, newest.FiveReset)
	add("seven_day", "7d", newest.Seven, newest.SevenReset)
	return r
}

// mine is picker's localOf rule: match the seat when both sides know it, else the folder.
func mine(a provider.Account, s picker.LocalSample) bool {
	if a.UserID != "" && s.Account != "" {
		return s.Account == a.UserID
	}
	return s.Slot == a.Key
}

// Models implements provider.Provider: the model aliases Claude Code accepts.
func (p *Provider) Models(ctx context.Context, a provider.Account) ([]provider.Model, error) {
	return []provider.Model{
		{ID: "opus", Name: "Claude Opus"},
		{ID: "sonnet", Name: "Claude Sonnet"},
		{ID: "haiku", Name: "Claude Haiku"},
	}, nil
}

// OpenURL implements provider.Provider: claude.ai for the account; a session has a link only
// when it already is one (a remote-control session URL).
func (p *Provider) OpenURL(a provider.Account, session string) string {
	if session != "" {
		if strings.HasPrefix(session, "https://claude.ai/") {
			return session
		}
		return ""
	}
	if p.OpenBase != "" {
		return p.OpenBase
	}
	return DefaultOpenURL
}

// JobUsage implements provider.Provider; Claude job usage is recorded by the status line and
// token rows, not read per job here.
func (p *Provider) JobUsage(ctx context.Context, a provider.Account, jobRef string) (provider.JobUsage, error) {
	return provider.JobUsage{}, provider.ErrUnsupported
}
