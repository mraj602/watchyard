package config

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
)

// ProviderConfig is one [providers.<id>] table: the settings of one agent CLI Watchyard
// can run work on (claude, grok, agy, codex; docs/providers.md). Every field is optional; Provider
// resolves the defaults.
type ProviderConfig struct {
	Enabled      *bool  `toml:"enabled"`
	Bin          string `toml:"bin"`
	DefaultModel string `toml:"default_model"`
	OpenURL      string `toml:"open_url"`
	// UsagePoll is how long a plan reading is reused, a Go duration ("5m"); "0" turns polling off.
	UsagePoll string `toml:"usage_poll"`
	// RemoteControl (agy): build browser links from `agy remote-control status`, and start
	// `wy agy run` runs with --remote-control. false opts out of both; Watchyard never starts
	// the standalone remote-control daemon.
	RemoteControl *bool `toml:"remote_control"`
	// Accounts are per-account display overrides keyed by the provider's account key
	// (the folder for Claude, "default" for the others). Their accounts besides "default" need
	// a home.
	Accounts map[string]ProviderAccount `toml:"accounts"`
}

// ProviderAccount is one providers.<id>.accounts.<key> table.
type ProviderAccount struct {
	Label  string `toml:"label"`
	Colour string `toml:"colour"`
	// Home is the account's data folder for grok (GROK_HOME, "~/.grok-2") and agy (the HOME
	// the CLI runs with, so its data lives in <home>/.gemini/antigravity-cli) and codex
	// (CODEX_HOME, "~/.codex-2"). "" is the CLI's own folder. Claude accounts are folders already and ignore it.
	Home string `toml:"home"`
}

// DefaultAccount is the key of a provider's own login (the CLI's own folder).
const DefaultAccount = "default"

// ProviderIDs are the provider ids config accepts, in display order.
var ProviderIDs = []string{"claude", "grok", "agy", "codex"}

// ResolvedProvider is a [providers.<id>] table with its defaults filled in.
type ResolvedProvider struct {
	ID            string
	Enabled       bool
	Bin           string
	DefaultModel  string
	OpenURL       string
	UsagePoll     time.Duration
	RemoteControl bool
	Accounts      map[string]ProviderAccount
}

var providerOpenURL = map[string]string{
	"claude": "https://claude.ai",
	"grok":   "https://grok.com",
	"agy":    "https://antigravity.google.com",
	"codex":  "https://chatgpt.com/codex",
}

var providerUsagePoll = map[string]time.Duration{"agy": 5 * time.Minute, "codex": 5 * time.Minute}

// Provider returns the settings of provider id over its defaults: enabled, the CLI found on
// PATH (Bin ""), the provider's web page as open_url, a 5-minute usage poll for agy and codex and
// remote_control on.
func (c Config) Provider(id string) ResolvedProvider {
	r := ResolvedProvider{ID: id, Enabled: true, OpenURL: providerOpenURL[id],
		UsagePoll: providerUsagePoll[id], RemoteControl: true, Accounts: map[string]ProviderAccount{}}
	p, ok := c.Providers[id]
	if !ok {
		return r
	}
	if p.Enabled != nil {
		r.Enabled = *p.Enabled
	}
	if p.RemoteControl != nil {
		r.RemoteControl = *p.RemoteControl
	}
	r.Bin, r.DefaultModel = p.Bin, p.DefaultModel
	if p.OpenURL != "" {
		r.OpenURL = p.OpenURL
	}
	if p.UsagePoll != "" {
		if d, err := parsePoll(p.UsagePoll); err == nil {
			r.UsagePoll = d
		}
	}
	for k, v := range p.Accounts {
		r.Accounts[k] = v
	}
	return r
}

const providersPrefix = "providers."

// providerFields are the fields of one providers.<id> table.
var providerFields = map[string]kind{
	"enabled": kBool, "bin": kString, "default_model": kString, "open_url": kString,
	"usage_poll": kString, "remote_control": kBool,
}

// providerAccountFields are the fields of one providers.<id>.accounts.<key> table.
var providerAccountFields = map[string]bool{"label": true, "colour": true, "home": true}

func validProviderID(id string) bool {
	for _, x := range ProviderIDs {
		if x == id {
			return true
		}
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// providerKey splits "providers.<id>.<field>" (acct "") or
// "providers.<id>.accounts.<key>.<field>", where <key> may contain dots ("~/.claude-2").
// The id and the field must be known.
func providerKey(key string) (id, acct, field string, ok bool) {
	rest, found := strings.CutPrefix(key, providersPrefix)
	if !found {
		return "", "", "", false
	}
	id, rest, found = strings.Cut(rest, ".")
	if !found || !validProviderID(id) {
		return "", "", "", false
	}
	if a, isAcct := strings.CutPrefix(rest, "accounts."); isAcct {
		i := strings.LastIndexByte(a, '.')
		if i <= 0 || i == len(a)-1 || !providerAccountFields[a[i+1:]] {
			return "", "", "", false
		}
		return id, a[:i], a[i+1:], true
	}
	if _, known := providerFields[rest]; !known {
		return "", "", "", false
	}
	return id, "", rest, true
}

func providerKeyUsage() error {
	return fmt.Errorf("usage: providers.<%s>.<field> <value> (fields: %s) or providers.<id>.accounts.<account>.<label|colour|home> <value>",
		strings.Join(ProviderIDs, "|"), strings.Join(sortedKeys(providerFields), ", "))
}

func parsePoll(v string) (time.Duration, error) {
	if v == "0" {
		return 0, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("want a duration such as 5m, or 0 for off, got %q", v)
	}
	return d, nil
}

func parseProviderField(key, field, v string) (any, error) {
	switch field {
	case "enabled", "remote_control":
		return parse(key, kBool, []string{v})
	case "bin":
		if strings.TrimSpace(v) == "" || strings.ContainsAny(v, "\n\r") {
			return nil, fmt.Errorf("%s: want the path of the CLI, got %q", key, v)
		}
		return v, nil
	case "default_model":
		if v == "" || strings.ContainsAny(v, " \t\n\r") {
			return nil, fmt.Errorf("%s: want a model id without spaces, got %q", key, v)
		}
		return v, nil
	case "open_url":
		u, err := url.Parse(v)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return nil, fmt.Errorf("%s: want an https URL, got %q", key, v)
		}
		return v, nil
	case "usage_poll":
		if _, err := parsePoll(v); err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		return v, nil
	case "label":
		if !ValidLabel(v) {
			return nil, fmt.Errorf("%s: invalid label %q (use a-z, 0-9 and -, at most 24 characters, starting with a letter or digit)", key, v)
		}
		return v, nil
	case "home":
		if strings.TrimSpace(v) == "" || strings.ContainsAny(v, "\n\r") || !(strings.HasPrefix(v, "/") || v == "~" || strings.HasPrefix(v, "~/")) {
			return nil, fmt.Errorf("%s: want an absolute folder or one starting with ~/, got %q", key, v)
		}
		return v, nil
	case "colour":
		if !colourRe.MatchString(v) {
			return nil, fmt.Errorf("%s: want a colour #rrggbb, got %q", key, v)
		}
		return v, nil
	}
	return nil, providerKeyUsage()
}

// providerPath is where a providers key lives in the document.
func providerPath(id, acct string) []string {
	if acct == "" {
		return []string{"providers", id}
	}
	return []string{"providers", id, "accounts", acct}
}

// unknownProviderKeys lists providers entries that this version does not know.
func unknownProviderKeys(v any) []string {
	m, ok := v.(map[string]any)
	if !ok {
		return []string{"providers"}
	}
	var out []string
	for id, t := range m {
		tm, ok := t.(map[string]any)
		if !ok || !validProviderID(id) {
			out = append(out, providersPrefix+id)
			continue
		}
		for field, fv := range tm {
			if field == "accounts" {
				am, ok := fv.(map[string]any)
				if !ok {
					out = append(out, providersPrefix+id+".accounts")
					continue
				}
				for acct, at := range am {
					atm, ok := at.(map[string]any)
					if !ok {
						out = append(out, providersPrefix+id+".accounts."+acct)
						continue
					}
					for f := range atm {
						if !providerAccountFields[f] {
							out = append(out, providersPrefix+id+".accounts."+acct+"."+f)
						}
					}
				}
				continue
			}
			if _, known := providerFields[field]; !known {
				out = append(out, providersPrefix+id+"."+field)
			}
		}
	}
	return out
}
