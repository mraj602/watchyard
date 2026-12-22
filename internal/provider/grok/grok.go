// Package grok is the provider adapter for xAI's Grok Build CLI. It wraps grokcli and the
// grokpeer records; it reads only ~/.grok/models_cache.json (models, auth method) and
// ~/.grok/experiments_remote.json (user_id), never the credential files.
package grok

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mraj602/watchyard/internal/grokcli"
	"github.com/mraj602/watchyard/internal/grokpeer"
	"github.com/mraj602/watchyard/internal/provider"
)

// DefaultOpenURL is the account link when config sets none.
const DefaultOpenURL = "https://grok.com"

// UnavailableLine is the account-list wording when grok cannot show the plan here.
const UnavailableLine = "plan usage unavailable (open /usage inside grok)"

// Provider is the Grok adapter. The zero value works on this machine's defaults.
type Provider struct {
	Home     string // home folder: Locate fallbacks and ~/.grok
	Bin      string // configured binary; "" locates it
	State    string // wy state folder (grokpeer records)
	OpenBase string // account link; "" is DefaultOpenURL
	Label    string // account label override
	Colour   string
	Default  string // configured default model
	// Accts are the configured accounts (home "" or key "default" is ~/.grok). A missing
	// default is implied.
	Accts []provider.AccountCfg
	Env   []string
	// WebDir is <state>/providers: where `wy providers web-reading` keeps grok.com's limits.
	WebDir string
	Now    func() time.Time
	// Locate replaces grokcli.Locate (tests).
	Locate func(home string) (string, error)

	// detected caches Detect: `grok --version` runs once per Provider, not once per call.
	detectOnce sync.Once
	detInstall provider.Install
	detOK      bool
}

// maxSessionUsageCalls caps the per-session `grok usage <id>` calls of one Sessions read (the
// newest records get them; older ones keep the record counts) so a tick cannot spend its whole
// budget there.
const maxSessionUsageCalls = 5

var _ provider.Provider = (*Provider)(nil)
var _ provider.SessionLister = (*Provider)(nil)

// ID implements provider.Provider.
func (p *Provider) ID() provider.ID { return provider.Grok }

func (p *Provider) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Provider) bin() (string, error) {
	if p.Bin != "" {
		if fi, err := os.Stat(p.Bin); err != nil || fi.IsDir() {
			return "", grokcli.ErrNotFound
		}
		return p.Bin, nil
	}
	loc := p.Locate
	if loc == nil {
		loc = grokcli.Locate
	}
	return loc(p.Home)
}

// Detect implements provider.Provider: the binary and `grok --version`.
func (p *Provider) Detect(ctx context.Context) (provider.Install, bool) {
	p.detectOnce.Do(func() { p.detInstall, p.detOK = p.detect(ctx) })
	return p.detInstall, p.detOK
}

func (p *Provider) detect(ctx context.Context) (provider.Install, bool) {
	bin, err := p.bin()
	if err != nil {
		return provider.Install{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, bin, "--version")
	c.WaitDelay = 2 * time.Second
	c.Env = p.Env
	out, _ := c.Output()
	v, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return provider.Install{Bin: bin, Version: v}, true
}

// cache is the part of ~/.grok/models_cache.json Watchyard reads (never "identity").
type cache struct {
	AuthMethod string          `json:"auth_method"`
	Models     json.RawMessage `json:"models"`
}

// GrokDir is the grok data folder of an account: <home>/.grok, or the account's own home.
func GrokDir(userHome string, ac provider.AccountCfg) string {
	if ac.Native() {
		return filepath.Join(userHome, ".grok")
	}
	return ac.Home
}

// AccountEnv is the environment of a grok run for account ac: nil (inherit) for the default
// login, else this process's environment with GROK_HOME set to the account's folder.
func AccountEnv(base []string, ac provider.AccountCfg) []string {
	if ac.Native() {
		return base
	}
	return provider.WithEnv(base, "GROK_HOME", ac.Home)
}

func (p *Provider) acct(key string) provider.AccountCfg {
	ac, _ := provider.FindAccount(p.Accts, key)
	return ac
}

func (p *Provider) grokDir(key string) string { return GrokDir(p.Home, p.acct(key)) }

func (p *Provider) env(key string) []string { return AccountEnv(p.Env, p.acct(key)) }

func (p *Provider) readCache(key string) (cache, bool) {
	var c cache
	b, err := os.ReadFile(filepath.Join(p.grokDir(key), "models_cache.json"))
	if err != nil || json.Unmarshal(b, &c) != nil {
		return cache{}, false
	}
	return c, true
}

// UserID reads user_id from ~/.grok/experiments_remote.json ("" when absent).
func UserID(home string) string { return userIDIn(filepath.Join(home, ".grok")) }

func userIDIn(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, "experiments_remote.json"))
	if err != nil {
		return ""
	}
	var v struct {
		UserID string `json:"user_id"`
	}
	if json.Unmarshal(b, &v) != nil {
		return ""
	}
	return v.UserID
}

// Accounts implements provider.Provider: "default" plus one account per configured home.
// Signed in is read from the models cache grok writes after a signed-in fetch; the email is
// not obtainable.
func (p *Provider) Accounts(ctx context.Context) ([]provider.Account, error) {
	if _, ok := p.Detect(ctx); !ok {
		return nil, nil
	}
	var out []provider.Account
	for _, ac := range provider.AccountsWithDefault(p.Accts) {
		a := provider.Account{Provider: provider.Grok, Key: ac.Key, Label: "grok", Colour: ac.Colour,
			UserID: userIDIn(p.grokDir(ac.Key))}
		switch {
		case !ac.Native():
			a.Label = "grok-" + ac.Key
			a.Env = []string{"GROK_HOME=" + ac.Home}
		case ac.Key != provider.DefaultKey:
			a.Label = ac.Key
		}
		if ac.Label != "" {
			a.Label = ac.Label
		} else if ac.Native() && p.Label != "" {
			a.Label = p.Label
		}
		if ac.Native() && ac.Colour == "" {
			a.Colour = p.Colour
		}
		if c, ok := p.readCache(ac.Key); ok && c.AuthMethod != "" {
			a.SignedIn, a.AuthNote = true, "auth "+c.AuthMethod
		}
		out = append(out, a)
	}
	return out, nil
}

// Estimate windows over Watchyard's own runs.
var estimateSpans = []struct {
	key, span string
	d         time.Duration
}{{"grok.local.5h", "5h", 5 * time.Hour}, {"grok.local.7d", "7d", 7 * 24 * time.Hour}}

// Usage implements provider.Provider. Grok prints the plan's usage only inside its TUI; on
// the shell route the reading is not Known and carries estimate windows: the cost and tokens
// of the sessions Watchyard ran whose last run falls in the window (whole sessions, so it can
// over-count).
func (p *Provider) Usage(ctx context.Context, a provider.Account) (provider.Reading, error) {
	r := provider.Reading{Source: provider.SourceLocalSession, At: p.now(), Windows: []provider.Window{}}
	bin, err := p.bin()
	if err != nil {
		r.Note = err.Error()
		return r, nil
	}
	plan, err := grokcli.PlanUsage(ctx, bin, p.env(a.Key))
	switch {
	case err == nil && plan.Available:
		r.Source, r.Raw = provider.SourceCLIUsage, plan.Text
		r.Note = "grok printed its plan usage; the shape is not parsed yet"
	default:
		r.Note = plan.Note
	}
	sess, _ := p.Sessions(ctx, a)
	r.Windows = EstimateWindows(sess, r.At)
	p.mergeWeb(&r, a.Key)
	return r, nil
}

// EstimateWindows sums sessions whose last run is within each window.
func EstimateWindows(sess []provider.Session, now time.Time) []provider.Window {
	out := []provider.Window{}
	for _, sp := range estimateSpans {
		var spend float64
		var tokens int64
		for _, s := range sess {
			if s.LastRun.IsZero() || now.Sub(s.LastRun) > sp.d {
				continue
			}
			tokens += s.TotalTokens
			if s.CostUSD != nil {
				spend += *s.CostUSD
			}
		}
		out = append(out, provider.Window{Key: sp.key, Span: sp.span, Estimate: true, SpendUSD: &spend, Tokens: tokens})
	}
	return out
}

// Sessions implements provider.SessionLister: the grokpeer records, each with `grok usage
// <id>` when grok answers, else the record's own run counts.
func (p *Provider) Sessions(ctx context.Context, a provider.Account) ([]provider.Session, error) {
	bin, berr := p.bin()
	h := &grokpeer.Host{State: p.State}
	var out []provider.Session
	n := 0
	for _, rec := range h.Records() {
		// Records of the native login written before it was named belong to it too.
		if !grokpeer.SameAccount(rec.Account, a.Key) && !(p.acct(a.Key).Native() && grokpeer.SameAccount(rec.Account, provider.DefaultKey)) {
			continue
		}
		i := n
		n++
		s := provider.Session{ID: rec.ID, Name: rec.Name, Model: rec.Model, Turns: rec.Turns,
			TotalTokens: int64(rec.Tokens), FromRecord: true, LastRun: rec.LastRun}
		if berr == nil && i < maxSessionUsageCalls && ctx.Err() == nil {
			if u, err := grokcli.UsageOf(ctx, bin, p.env(a.Key), rec.ID); err == nil {
				c := u.CostUSD()
				s = provider.Session{ID: rec.ID, Name: rec.Name, Model: u.Model, Turns: u.Turns, Calls: u.Calls,
					TotalTokens: int64(u.TotalTokens), InputTokens: int64(u.InputTokens), OutputTokens: int64(u.OutputTokens),
					CachedTokens: int64(u.CachedTokens), CostUSD: &c, LastRun: rec.LastRun}
			}
		}
		out = append(out, s)
	}
	return out, nil
}

// Line is the account-list text of one session, as `wy grok usage <id>` prints it.
func Line(s provider.Session) string {
	if s.FromRecord {
		return fmt.Sprintf("%d turns, %d tokens (watchyard runs)", s.Turns, s.TotalTokens)
	}
	var c float64
	if s.CostUSD != nil {
		c = *s.CostUSD
	}
	return fmt.Sprintf("%d turns, %d model calls, %d tokens (%d in, %d out, %d cached), about $%.3f, %s",
		s.Turns, s.Calls, s.TotalTokens, s.InputTokens, s.OutputTokens, s.CachedTokens, c, s.Model)
}

// AccountLine implements the account-list summary: grok's plan text and grok.com's limits
// (the labelled web windows) when there are any, else UnavailableLine.
func (p *Provider) AccountLine(r provider.Reading) string {
	var parts []string
	if r.Source == provider.SourceCLIUsage && r.Raw != "" {
		parts = append(parts, "plan "+r.Raw)
	}
	for _, w := range r.Windows {
		if strings.HasPrefix(w.Key, "grok.web.") {
			parts = append(parts, provider.WindowLine(w, r.At))
		}
	}
	if len(parts) == 0 {
		return UnavailableLine
	}
	return strings.Join(parts, "; ")
}

// SessionLine implements the account-list session text.
func (p *Provider) SessionLine(s provider.Session) string { return Line(s) }

// Models implements provider.Provider: ~/.grok/models_cache.json, else `grok models`.
func (p *Provider) Models(ctx context.Context, a provider.Account) ([]provider.Model, error) {
	if c, ok := p.readCache(a.Key); ok {
		if ms, err := ParseModelsCache(c.Models); err == nil && len(ms) > 0 {
			for i := range ms {
				ms[i].Default = ms[i].ID == p.Default
			}
			return ms, nil
		}
	}
	bin, err := p.bin()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, bin, "models")
	c.WaitDelay = 2 * time.Second
	c.Env = p.env(a.Key)
	out, err := c.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("grok models failed")
	}
	return ParseModelsText(string(out)), nil
}

// ParseModelsCache reads the "models" object of models_cache.json, in file order.
func ParseModelsCache(raw json.RawMessage) ([]provider.Model, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, fmt.Errorf("models: want an object")
	}
	var out []provider.Model
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := t.(string)
		var e struct {
			Info struct {
				ID             string `json:"id"`
				Name           string `json:"name"`
				ContextWindow  int    `json:"context_window"`
				ContextWindows []int  `json:"context_windows"`
				Hidden         bool   `json:"hidden"`
				Efforts        []struct {
					ID string `json:"id"`
				} `json:"reasoning_efforts"`
			} `json:"info"`
		}
		if err := dec.Decode(&e); err != nil {
			return nil, err
		}
		m := provider.Model{ID: e.Info.ID, Name: e.Info.Name, Hidden: e.Info.Hidden, ContextTokens: e.Info.ContextWindows}
		if m.ID == "" {
			m.ID = key
		}
		if len(m.ContextTokens) == 0 && e.Info.ContextWindow > 0 {
			m.ContextTokens = []int{e.Info.ContextWindow}
		}
		for _, x := range e.Info.Efforts {
			m.Efforts = append(m.Efforts, x.ID)
		}
		out = append(out, m)
	}
	return out, nil
}

// ParseModelsText reads `grok models`: "  * grok-4.7 (default)" and "  - grok-4.6" lines.
func ParseModelsText(s string) []provider.Model {
	var out []provider.Model
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		var rest string
		var ok bool
		if rest, ok = strings.CutPrefix(l, "* "); !ok {
			if rest, ok = strings.CutPrefix(l, "- "); !ok {
				continue
			}
		}
		id, tail, _ := strings.Cut(strings.TrimSpace(rest), " ")
		if id == "" {
			continue
		}
		out = append(out, provider.Model{ID: id, Default: strings.Contains(tail, "(default)")})
	}
	return out
}

// OpenURL implements provider.Provider: grok.com for the account; Grok sessions have no link.
func (p *Provider) OpenURL(a provider.Account, session string) string {
	if session != "" {
		return ""
	}
	if p.OpenBase != "" {
		return p.OpenBase
	}
	return DefaultOpenURL
}

// JobUsage implements provider.Provider with `grok usage <session>`.
func (p *Provider) JobUsage(ctx context.Context, a provider.Account, jobRef string) (provider.JobUsage, error) {
	bin, err := p.bin()
	if err != nil {
		return provider.JobUsage{}, err
	}
	u, err := grokcli.UsageOf(ctx, bin, p.env(a.Key), jobRef)
	if err != nil {
		return provider.JobUsage{}, err
	}
	c := u.CostUSD()
	return provider.JobUsage{Model: u.Model, InputTokens: int64(u.InputTokens), OutputTokens: int64(u.OutputTokens),
		CachedTokens: int64(u.CachedTokens), CostUSD: &c}, nil
}
