// Package agy is the provider adapter for Google's Antigravity CLI. It wraps agycli: plan
// quota from /usage, credits from /credits, models from `agy models` and /model, the email
// from agy's log, browser links from `agy remote-control status`. It never reads
// oauth_creds.json and never starts the standalone remote-control daemon (`wy agy run` starts
// runs with --remote-control when remote_control is true).
package agy

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/mraj602/watchyard/internal/agycli"
	"github.com/mraj602/watchyard/internal/provider"
)

// DefaultOpenURL is the account link when config sets none.
const DefaultOpenURL = "https://antigravity.google.com"

// APIKeyNote is the auth note when /usage exits 2.
const APIKeyNote = "api-key, no plan quota"

// Provider is the agy adapter.
type Provider struct {
	Home     string // home folder: ~/.local/bin/agy fallback and the log folder
	Bin      string // configured binary; "" locates it
	OpenBase string // "" is DefaultOpenURL
	Label    string
	Colour   string
	Default  string // configured default model
	// Accts are the configured accounts: a non-default account runs agy with HOME set to its
	// Home, so its data (login, conversations, log) lives in <home>/.gemini/antigravity-cli.
	// A missing default is implied.
	Accts []provider.AccountCfg
	// RemoteControl builds session links from `agy remote-control status` (config, default on).
	RemoteControl bool
	CacheDir      string // agycli disk cache; "" keeps it in memory
	Env           []string
	TTL           time.Duration // 0 is agycli.TTL
	Now           func() time.Time
	// Locate replaces agycli.Locate (tests).
	Locate func(home string) (string, error)

	mu      sync.Mutex
	clients map[string]*agycli.Client
}

// AccountEnv is the environment of an agy process for account ac: base (nil inherits) for the
// default login, else this process's environment with HOME set to the account's home. Setting
// HOME is what isolates agy's login and conversations; its own *_DIR variables do not.
func AccountEnv(base []string, ac provider.AccountCfg) []string {
	if ac.Key == provider.DefaultKey || ac.Key == "" || ac.Home == "" {
		return base
	}
	return provider.WithEnv(base, "HOME", ac.Home)
}

// DataHome is the HOME whose .gemini folder holds the account's agy data.
func DataHome(userHome string, ac provider.AccountCfg) string {
	if ac.Key == provider.DefaultKey || ac.Key == "" || ac.Home == "" {
		return userHome
	}
	return ac.Home
}

func (p *Provider) acct(key string) provider.AccountCfg {
	ac, _ := provider.FindAccount(p.Accts, key)
	return ac
}

var _ provider.Provider = (*Provider)(nil)

// ID implements provider.Provider.
func (p *Provider) ID() provider.ID { return provider.Agy }

func (p *Provider) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Provider) bin() (string, error) {
	if p.Bin != "" {
		if fi, err := os.Stat(p.Bin); err != nil || fi.IsDir() {
			return "", agycli.ErrNotFound
		}
		return p.Bin, nil
	}
	loc := p.Locate
	if loc == nil {
		loc = agycli.Locate
	}
	return loc(p.Home)
}

func (p *Provider) cli() (*agycli.Client, error) { return p.cliFor(provider.DefaultKey) }

// cliFor is the client of one account (one per key, so caches and env stay apart).
func (p *Provider) cliFor(key string) (*agycli.Client, error) {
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
	scope := ""
	if key != provider.DefaultKey {
		scope = key
	}
	c := &agycli.Client{Bin: bin, Env: AccountEnv(p.Env, p.acct(key)), CacheDir: p.CacheDir, TTL: p.TTL, Now: p.Now, Scope: scope}
	if p.clients == nil {
		p.clients = map[string]*agycli.Client{}
	}
	p.clients[key] = c
	return c, nil
}

// Detect implements provider.Provider.
func (p *Provider) Detect(ctx context.Context) (provider.Install, bool) {
	c, err := p.cli()
	if err != nil {
		return provider.Install{}, false
	}
	return provider.Install{Bin: c.Bin, Version: c.Version(ctx)}, true
}

// Accounts implements provider.Provider: "default" plus one account per configured home,
// each with the email from its agy log. An API-key login (/usage exits 2) is signed in with
// AuthNote APIKeyNote.
func (p *Provider) Accounts(ctx context.Context) ([]provider.Account, error) {
	if _, err := p.cli(); err != nil {
		return nil, nil
	}
	var out []provider.Account
	for _, ac := range provider.AccountsWithDefault(p.Accts) {
		c, err := p.cliFor(ac.Key)
		if err != nil {
			continue
		}
		a := provider.Account{Provider: provider.Agy, Key: ac.Key, Label: "agy", Colour: ac.Colour,
			Email: agycli.Email(DataHome(p.Home, ac))}
		if ac.Key != provider.DefaultKey {
			a.Label = "agy-" + ac.Key
			a.Env = []string{"HOME=" + ac.Home}
		}
		if ac.Label != "" {
			a.Label = ac.Label
		} else if ac.Key == provider.DefaultKey && p.Label != "" {
			a.Label = p.Label
		}
		if ac.Key == provider.DefaultKey && ac.Colour == "" {
			a.Colour = p.Colour
		}
		switch _, err := c.Usage(ctx); {
		case errors.Is(err, agycli.ErrAPIKey):
			a.SignedIn, a.AuthNote = true, APIKeyNote
		case err == nil:
			a.SignedIn = true
		default:
			a.SignedIn = a.Email != ""
		}
		out = append(out, a)
	}
	return out, nil
}

// WindowKey maps a /usage bucket id to the window key: gemini-5h -> agy.gemini.5h,
// 3p-weekly -> agy.3p.weekly.
func WindowKey(bucket string) string {
	if i := strings.LastIndexByte(bucket, '-'); i > 0 {
		return "agy." + bucket[:i] + "." + bucket[i+1:]
	}
	return "agy." + bucket
}

// Windows turns /usage into windows, in agy's order.
func Windows(u agycli.Usage) []provider.Window {
	out := []provider.Window{}
	for _, g := range u.Groups {
		for _, b := range g.Buckets {
			w := provider.Window{Key: WindowKey(b.ID), Group: g.Name, Span: b.Window,
				UsedPct: provider.Pct(agycli.UsedPct(b.RemainingFraction))}
			if !b.ResetTime.IsZero() {
				t := b.ResetTime
				w.ResetsAt = &t
			}
			out = append(out, w)
		}
	}
	return out
}

// Usage implements provider.Provider: /usage and /credits.
func (p *Provider) Usage(ctx context.Context, a provider.Account) (provider.Reading, error) {
	r := provider.Reading{Source: provider.SourceCLIUsage, At: p.now(), Windows: []provider.Window{}}
	c, err := p.cliFor(a.Key)
	if err != nil {
		r.Note = err.Error()
		return r, nil
	}
	u, err := c.Usage(ctx)
	switch {
	case errors.Is(err, agycli.ErrAPIKey):
		r.Note = APIKeyNote
		return r, nil
	case err != nil:
		r.Note = err.Error()
		return r, nil
	}
	r.Known, r.Windows = true, Windows(u)
	if cr, err := c.Credits(ctx); err == nil {
		v := cr.Remaining
		r.Credits = &v
	}
	return r, nil
}

// QuotaGroup is the /usage group a model draws from.
func QuotaGroup(id string) string {
	if strings.HasPrefix(id, "gemini") {
		return "Gemini Models"
	}
	return "Claude and GPT models"
}

// Models implements provider.Provider: `agy models`, the default marked from config or /model.
func (p *Provider) Models(ctx context.Context, a provider.Account) ([]provider.Model, error) {
	c, err := p.cliFor(a.Key)
	if err != nil {
		return nil, err
	}
	ls, err := c.Models(ctx)
	if err != nil {
		return nil, err
	}
	def := p.Default
	if def == "" {
		if m, err := c.Model(ctx); err == nil {
			def = m.ID
		}
	}
	out := make([]provider.Model, 0, len(ls))
	for _, l := range ls {
		out = append(out, provider.Model{ID: l.ID, Name: l.Name, QuotaGroup: QuotaGroup(l.ID), Default: l.ID == def})
	}
	return out, nil
}

// OpenURL implements provider.Provider. The account link is the account's remote-control
// page (the hub's board shows it as "Open") when remote_control is on and agy reports an
// instance for that account, and the web origin otherwise. A session (agy conversation id)
// links to its own remote-control page under the same conditions, "" otherwise.
func (p *Provider) OpenURL(a provider.Account, session string) string {
	base := p.OpenBase
	if base == "" {
		base = DefaultOpenURL
	}
	if !p.RemoteControl {
		if session == "" {
			return base
		}
		return ""
	}
	c, err := p.cliFor(a.Key)
	if err != nil {
		if session == "" {
			return base
		}
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), agycli.Timeout)
	defer cancel()
	inst, err := c.RemoteControlInstance(ctx)
	if err != nil || inst == "" {
		if session == "" {
			return base
		}
		return ""
	}
	if session == "" {
		return InstanceURL(base, inst)
	}
	return SessionURL(base, inst, session)
}

// InstanceURL is the remote-control page of an instance, which lists its conversations.
func InstanceURL(base, instance string) string {
	return fmt.Sprintf("%s/r/%s", strings.TrimRight(base, "/"), url.PathEscape(instance))
}

// SessionURL is the remote-control link of a conversation; "" without an instance.
func SessionURL(base, instance, conversation string) string {
	if instance == "" || conversation == "" {
		return ""
	}
	return fmt.Sprintf("%s/r/%s?p=%s", strings.TrimRight(base, "/"), url.PathEscape(instance),
		url.QueryEscape("c/"+conversation))
}

// JobUsage implements provider.Provider. agy has no per-conversation usage query: `wy agy
// run` records each run's usage itself (agycli.ParseRun) in the job store.
func (p *Provider) JobUsage(ctx context.Context, a provider.Account, jobRef string) (provider.JobUsage, error) {
	return provider.JobUsage{}, provider.ErrUnsupported
}
