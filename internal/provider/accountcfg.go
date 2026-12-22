package provider

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DefaultKey is the key of a provider's own login (the CLI's own data folder).
const DefaultKey = "default"

// AccountCfg is one configured grok or agy account: [providers.<id>.accounts.<Key>].
type AccountCfg struct {
	Key    string
	Home   string // data folder, "~" expanded; "" for the default login
	Label  string
	Colour string
}

// Native reports whether the account is the CLI's own login (no home of its own): the
// synthetic "default", or an account the owner named for the CLI's own folder (grok-1).
func (a AccountCfg) Native() bool { return a.Home == "" }

// ExpandHome turns "~" and "~/x" into paths under userHome; other paths are cleaned as is.
func ExpandHome(userHome, p string) string {
	switch {
	case p == "":
		return ""
	case p == "~":
		return userHome
	case strings.HasPrefix(p, "~/"):
		return filepath.Join(userHome, p[2:])
	}
	return filepath.Clean(p)
}

// WithEnv returns base (nil: this process's environment) with k=v set, replacing any earlier k.
func WithEnv(base []string, k, v string) []string {
	if base == nil {
		base = os.Environ()
	}
	out := make([]string, 0, len(base)+1)
	for _, kv := range base {
		if !strings.HasPrefix(kv, k+"=") {
			out = append(out, kv)
		}
	}
	return append(out, k+"="+v)
}

// SortAccounts puts the default account first and the rest in key order.
func SortAccounts(a []AccountCfg) {
	sort.SliceStable(a, func(i, j int) bool {
		if (a[i].Key == DefaultKey) != (a[j].Key == DefaultKey) {
			return a[i].Key == DefaultKey
		}
		return a[i].Key < a[j].Key
	})
}

// FindAccount returns the entry for key (a missing default is the zero default account).
func FindAccount(list []AccountCfg, key string) (AccountCfg, bool) {
	if key == "" {
		key = DefaultKey
	}
	for _, a := range list {
		if a.Key == key {
			return a, true
		}
	}
	if key == DefaultKey {
		// "default" is an alias of the native login, whatever the owner named it.
		for _, a := range list {
			if a.Native() {
				return a, true
			}
		}
		return AccountCfg{Key: DefaultKey}, true
	}
	return AccountCfg{}, false
}

// AccountsWithDefault returns list with a default entry added when no account is the CLI's
// own login (so a login named for the CLI's own folder is never listed twice).
func AccountsWithDefault(list []AccountCfg) []AccountCfg {
	out := append([]AccountCfg(nil), list...)
	native := false
	for _, a := range out {
		if a.Native() {
			native = true
		}
	}
	if !native {
		out = append(out, AccountCfg{Key: DefaultKey})
	}
	SortAccounts(out)
	return out
}
