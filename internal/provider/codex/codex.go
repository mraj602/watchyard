// Package codex is the provider adapter for OpenAI's Codex CLI. It wraps codexcli: sign-in
// from `codex login status`; email, plan, rate limits and models from `codex app-server`.
// It never reads auth.json. See docs/providers.md, Codex.
package codex

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/mraj602/watchyard/internal/codexcli"
	"github.com/mraj602/watchyard/internal/provider"
	"github.com/mraj602/watchyard/internal/version"
)

// DefaultOpenURL is the account link when config sets none.
const DefaultOpenURL = "https://chatgpt.com/codex"

// APIKeyNote is the auth note of an API key login.
const APIKeyNote = "api-key, no plan quota"

// Provider is the codex adapter.
type Provider struct {
	Home     string // home folder: the ~/.local/bin/codex fallback
	Bin      string // configured binary; "" locates it
	OpenBase string // "" is DefaultOpenURL
	Default  string // configured default model
	// Accts are the configured accounts: a non-default account runs codex with CODEX_HOME
	// set to its Home. A missing default is implied.
	Accts    []provider.AccountCfg
	CacheDir string // codexcli disk cache; "" keeps it in memory
	Env      []string
	TTL      time.Duration // 0 is codexcli.TTL
	Now      func() time.Time
	// Locate replaces codexcli.Locate (tests).
	Locate func(home string) (string, error)

	mu      sync.Mutex
	clients map[string]*codexcli.Client
}

// AccountEnv is the environment of a codex process for account ac: base (nil inherits) for
// the default login, else this process's environment with CODEX_HOME set.
func AccountEnv(base []string, ac provider.AccountCfg) []string {
	if ac.Native() {
		return base
	}
	return provider.WithEnv(base, "CODEX_HOME", ac.Home)
}

var _ provider.Provider = (*Provider)(nil)

// ID implements provider.Provider.
func (p *Provider) ID() provider.ID { return provider.Codex }

func (p *Provider) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Provider) bin() (string, error) {
	if p.Bin != "" {
		if fi, err := os.Stat(p.Bin); err != nil || fi.IsDir() {
			return "", codexcli.ErrNotFound
		}
		return p.Bin, nil
	}
	loc := p.Locate
	if loc == nil {
		loc = codexcli.Locate
	}
	return loc(p.Home)
}

// client is the client of one account (one per key, so caches and env stay apart).
func (p *Provider) client(key string) (*codexcli.Client, error) {
	if key == "" {
		key = provider.DefaultKey
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if c := p.clients[key]; c != nil {
		return c, nil
	}
	bin, err := p.bin()
	if err != nil {
		return nil, err
	}
	ac, _ := provider.FindAccount(p.Accts, key)
	// The cache is per login: two accounts (or a moved home) never share one answer.
	scope := key + "\x00" + ac.Home
	c := &codexcli.Client{Bin: bin, Env: AccountEnv(p.Env, ac), CacheDir: p.CacheDir, TTL: p.TTL, Now: p.Now,
		Scope: scope, ClientVersion: version.Version}
	if p.clients == nil {
		p.clients = map[string]*codexcli.Client{}
	}
	p.clients[key] = c
	return c, nil
}

// Detect implements provider.Provider.
func (p *Provider) Detect(ctx context.Context) (provider.Install, bool) {
	c, err := p.client(provider.DefaultKey)
	if err != nil {
		return provider.Install{}, false
	}
	return provider.Install{Bin: c.Bin, Version: c.Version(ctx)}, true
}

// Accounts implements provider.Provider: "default" plus one account per configured home.
func (p *Provider) Accounts(ctx context.Context) ([]provider.Account, error) {
	if _, err := p.bin(); err != nil {
		return nil, nil
	}
	var out []provider.Account
	for _, ac := range provider.AccountsWithDefault(p.Accts) {
		c, err := p.client(ac.Key)
		if err != nil {
			continue
		}
		a := provider.Account{Provider: provider.Codex, Key: ac.Key, Label: "codex", Colour: ac.Colour}
		switch {
		case !ac.Native():
			a.Label = "codex-" + ac.Key
			a.Env = []string{"CODEX_HOME=" + ac.Home}
		case ac.Key != provider.DefaultKey:
			a.Label = ac.Key
		}
		if ac.Label != "" {
			a.Label = ac.Label
		}
		if i, err := c.Info(ctx); err != nil {
			a.AuthNote = err.Error()
		} else {
			a.SignedIn, a.Email, a.UserID, a.Plan = i.SignedIn, i.Email, i.UserID, i.Plan
			if i.Method == codexcli.MethodAPIKey {
				a.AuthNote = APIKeyNote
			}
		}
		out = append(out, a)
	}
	return out, nil
}

// Windows turns codex's primary and secondary rate limit windows into windows, named by
// their length: 300 minutes is "5h", 10080 is "weekly".
func Windows(l codexcli.Limits) []provider.Window {
	out := []provider.Window{}
	for _, x := range []struct {
		slot string
		w    *codexcli.Window
	}{{"primary", l.Primary}, {"secondary", l.Secondary}} {
		if x.w == nil {
			continue
		}
		key, span := x.slot, ""
		if m := x.w.WindowDurationMins; m != nil && *m > 0 {
			switch *m {
			case 300:
				span = "5h"
			case 10080:
				span = "weekly"
			default:
				span = provider.FormatSpan(time.Duration(*m) * time.Minute)
			}
			key = span
		}
		w := provider.Window{Key: fmt.Sprintf("codex.%s", key), Span: span,
			UsedPct: provider.Pct(min(100, max(0, x.w.UsedPercent)))}
		if r := x.w.ResetsAt; r != nil && *r > 0 {
			t := time.Unix(*r, 0).UTC()
			w.ResetsAt = &t
		}
		out = append(out, w)
	}
	return out
}

// Usage implements provider.Provider: account/rateLimits/read.
func (p *Provider) Usage(ctx context.Context, a provider.Account) (provider.Reading, error) {
	r := provider.Reading{Source: provider.SourceCLIUsage, At: p.now(), Windows: []provider.Window{}}
	c, err := p.client(a.Key)
	if err != nil {
		r.Note = err.Error()
		return r, nil
	}
	i, err := c.Info(ctx)
	switch {
	case err != nil:
		r.Note = err.Error()
	case !i.SignedIn:
		r.Note = "not signed in"
	case i.Limits != nil:
		r.Known, r.At, r.Windows = true, i.At, Windows(*i.Limits)
	case i.Method == codexcli.MethodAPIKey:
		r.Note = APIKeyNote
	default:
		r.Note = i.LimitsNote
	}
	return r, nil
}

// Models implements provider.Provider: model/list, the default marked from config or codex.
func (p *Provider) Models(ctx context.Context, a provider.Account) ([]provider.Model, error) {
	c, err := p.client(a.Key)
	if err != nil {
		return nil, err
	}
	i, err := c.Info(ctx)
	if err != nil {
		return nil, err
	}
	if len(i.Models) == 0 && i.ModelsNote != "" {
		return nil, fmt.Errorf("%s", i.ModelsNote)
	}
	out := make([]provider.Model, 0, len(i.Models))
	for _, m := range i.Models {
		def := m.Default
		if p.Default != "" {
			def = m.ID == p.Default
		}
		out = append(out, provider.Model{ID: m.ID, Name: m.Name, Efforts: m.Efforts, Default: def, Hidden: m.Hidden})
	}
	return out, nil
}

// OpenURL implements provider.Provider: the Codex page for the account. A local `codex exec`
// thread has no browser link.
func (p *Provider) OpenURL(_ provider.Account, session string) string {
	if session != "" {
		return ""
	}
	if p.OpenBase != "" {
		return p.OpenBase
	}
	return DefaultOpenURL
}

// JobUsage implements provider.Provider. `wy codex run` records each run's usage itself.
func (p *Provider) JobUsage(context.Context, provider.Account, string) (provider.JobUsage, error) {
	return provider.JobUsage{}, provider.ErrUnsupported
}
