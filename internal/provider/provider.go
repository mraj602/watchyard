// Package provider is the seam between Watchyard and the agent CLIs it can run work on:
// Claude Code, xAI's Grok Build, Google's Antigravity CLI (agy) and OpenAI's Codex CLI. One adapter per CLI
// reports the install, the logins, the plan usage, the models and the browser links, so the
// commands and (later) the hub treat them the same way (docs/providers.md).
//
// Adapters must be cheap or cached, must degrade rather than fail when a CLI cannot report
// something (Reading.Known false with a note), and must never read credential files or the
// environment of other processes.
package provider

import (
	"context"
	"errors"
	"time"
)

// ID names a provider.
type ID string

// The providers this build knows.
const (
	Claude ID = "claude"
	Grok   ID = "grok"
	Agy    ID = "agy"
	Codex  ID = "codex"
)

// IDs lists the known providers in display order.
var IDs = []ID{Claude, Grok, Agy, Codex}

// Valid reports whether id is a known provider.
func Valid(id ID) bool {
	for _, x := range IDs {
		if x == id {
			return true
		}
	}
	return false
}

// ErrUnsupported is returned by a method a provider cannot answer (e.g. JobUsage before
// outcome recording exists for it).
var ErrUnsupported = errors.New("not supported by this provider")

// Provider is implemented once per CLI.
type Provider interface {
	ID() ID
	// Detect reports whether the CLI is installed (path and version) on this machine.
	Detect(ctx context.Context) (Install, bool)
	// Accounts lists the logins this machine has for the provider: one per config folder for
	// Claude, "default" plus the configured ones for the others.
	Accounts(ctx context.Context) ([]Account, error)
	// Usage returns the plan reading of one account. When the provider cannot report it the
	// reading has Known false and a Note; that is not an error.
	Usage(ctx context.Context, a Account) (Reading, error)
	// Models lists the selectable models, facts only.
	Models(ctx context.Context, a Account) ([]Model, error)
	// OpenURL is the browser link of the account (session "") or of one session; "" when
	// there is none.
	OpenURL(a Account, session string) string
	// JobUsage reads the tokens and cost of one finished job.
	JobUsage(ctx context.Context, a Account, jobRef string) (JobUsage, error)
}

// SessionLister is implemented by a provider that knows the sessions Watchyard ran on it
// (Grok: the grokpeer records).
type SessionLister interface {
	Sessions(ctx context.Context, a Account) ([]Session, error)
}

// Liner is implemented by a provider that words its `wy account list` lines itself.
type Liner interface {
	AccountLine(r Reading) string
	SessionLine(s Session) string
}

// Install is where the CLI is and which version it is.
type Install struct {
	Bin     string `json:"bin"`
	Version string `json:"version,omitempty"`
}

// Account is one login of a provider on this machine.
type Account struct {
	Provider ID `json:"provider"`
	// Key is stable per machine: the folder for Claude ("~/.claude-2"), "default" for Grok
	// and agy.
	Key   string `json:"key"`
	Label string `json:"label"`
	// Colour is a per-account display colour (config), "" when unset.
	Colour   string `json:"colour,omitempty"`
	Machine  string `json:"machine,omitempty"`
	Email    string `json:"email,omitempty"`   // "" when not obtainable (Grok)
	UserID   string `json:"user_id,omitempty"` // a non-secret provider user id
	Plan     string `json:"plan,omitempty"`
	SignedIn bool   `json:"signed_in"`
	AuthNote string `json:"auth_note,omitempty"` // e.g. "api-key, no plan quota"
	// Env is what a launch against this account needs (Claude: CLAUDE_CONFIG_DIR).
	Env []string `json:"env,omitempty"`
}

// Reading sources.
const (
	SourceStatusline   = "statusline"
	SourceWeb          = "web"
	SourceCLIUsage     = "cli-usage"
	SourceLocalSession = "local-sessions"
)

// Reading is the plan usage of one account.
type Reading struct {
	// Known is true when the windows are the provider's own numbers.
	Known   bool      `json:"known"`
	Source  string    `json:"source,omitempty"`
	At      time.Time `json:"at"`
	Windows []Window  `json:"windows"`
	Credits *float64  `json:"credits,omitempty"` // agy remaining_credits
	// Raw is the CLI's own usage text when Watchyard does not parse its shape (grok).
	Raw  string `json:"raw,omitempty"`
	Note string `json:"note,omitempty"` // verbatim reason when !Known
}

// Window is one usage window.
type Window struct {
	// Key is provider-scoped: "five_hour", "seven_day", "agy.gemini.5h", "grok.local.7d".
	Key   string `json:"key"`
	Group string `json:"group,omitempty"` // agy quota group; "" for Claude
	Span  string `json:"span,omitempty"`  // "5h", "7d" or "weekly"
	// UsedPct is 0-100, nil when the provider has no limit to measure against (an estimate).
	UsedPct  *float64   `json:"used_pct"`
	ResetsAt *time.Time `json:"resets_at,omitempty"`
	// Estimate marks numbers Watchyard summed itself (Grok: its own runs), not the plan's.
	Estimate bool `json:"estimate,omitempty"`
	// SpendUSD and Tokens are the estimated spend of an Estimate window.
	SpendUSD *float64 `json:"spend_usd,omitempty"`
	Tokens   int64    `json:"tokens,omitempty"`
	// Label is display text for a window whose Key is not enough ("grok.com limits · Grok 4
	// (2h)"); Remaining and Total are the counts of a limit shown as "n of m" (grok.com).
	Label     string `json:"label,omitempty"`
	Remaining *int64 `json:"remaining,omitempty"`
	Total     *int64 `json:"total,omitempty"`
}

// Model is one selectable model; facts only.
type Model struct {
	ID            string   `json:"id"`
	Name          string   `json:"name,omitempty"`
	Efforts       []string `json:"efforts,omitempty"`
	ContextTokens []int    `json:"context_tokens,omitempty"`
	QuotaGroup    string   `json:"quota_group,omitempty"`
	Default       bool     `json:"default,omitempty"`
	Hidden        bool     `json:"hidden,omitempty"`
}

// JobUsage is what one finished job used.
type JobUsage struct {
	Model          string        `json:"model,omitempty"`
	InputTokens    int64         `json:"input_tokens"`
	OutputTokens   int64         `json:"output_tokens"`
	CachedTokens   int64         `json:"cached_tokens"`
	ThinkingTokens int64         `json:"thinking_tokens"`
	CostUSD        *float64      `json:"cost_usd,omitempty"` // nil when not reported (agy)
	Duration       time.Duration `json:"duration_ns,omitempty"`
}

// Session is one session Watchyard ran on a provider.
type Session struct {
	ID           string   `json:"id"`
	Name         string   `json:"name,omitempty"`
	Model        string   `json:"model,omitempty"`
	Turns        int      `json:"turns"`
	Calls        int      `json:"calls,omitempty"`
	TotalTokens  int64    `json:"total_tokens"`
	InputTokens  int64    `json:"input_tokens,omitempty"`
	OutputTokens int64    `json:"output_tokens,omitempty"`
	CachedTokens int64    `json:"cached_tokens,omitempty"`
	CostUSD      *float64 `json:"cost_usd,omitempty"`
	// FromRecord: the CLI could not be asked; the numbers are Watchyard's own run counts.
	FromRecord bool      `json:"from_record,omitempty"`
	LastRun    time.Time `json:"last_run,omitzero"`
	OpenURL    string    `json:"open_url,omitempty"`
}

// Pct returns a pointer to v (for Window.UsedPct).
func Pct(v float64) *float64 { return &v }
