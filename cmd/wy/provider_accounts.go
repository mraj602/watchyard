package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/paths"
	"github.com/mraj602/watchyard/internal/provider"
	agyprov "github.com/mraj602/watchyard/internal/provider/agy"
	codexprov "github.com/mraj602/watchyard/internal/provider/codex"
	grokprov "github.com/mraj602/watchyard/internal/provider/grok"
)

// providerDirs resolves the Watchyard folders (a seam for tests).
var providerDirs = func() (paths.Dirs, error) { return paths.Resolve(paths.FromOS()) }

// loadProviderConfig reads config.toml, falling back to the defaults.
func loadProviderConfig() (config.Config, paths.Dirs, error) {
	d, err := providerDirs()
	if err != nil {
		return config.Defaults(), paths.Dirs{}, err
	}
	cfg := config.Defaults()
	if f, err := config.Load(d.Config.Path); err == nil {
		if c, err := f.Typed(); err == nil {
			cfg = c
		}
	}
	return cfg, d, nil
}

// providerAcctCfgs lists the configured accounts of grok, agy or codex with "~" expanded, the
// default first. Entries without a home (other than "default") are skipped: they only
// override a label or colour of an account that has no data folder of its own.
//
// An account whose home is the CLI's own folder is that login under its own name: it has no
// Home (the CLI runs untouched) and replaces the synthetic "default", so one login is never
// listed twice.
func providerAcctCfgs(cfg config.Config, id string) []provider.AccountCfg {
	home := grokHome()
	native := providerNativeDir(id)
	rp := cfg.Provider(id)
	var out []provider.AccountCfg
	named := false // some account other than "default" is the CLI's own login
	for _, k := range sortedAcctKeys(rp.Accounts) {
		a := rp.Accounts[k]
		if k != provider.DefaultKey && a.Home == "" {
			continue
		}
		ac := provider.AccountCfg{Key: k, Label: a.Label, Colour: a.Colour}
		if k != provider.DefaultKey {
			if dir := provider.ExpandHome(home, a.Home); dir != native {
				ac.Home = dir
			} else {
				named = true
			}
		}
		out = append(out, ac)
	}
	if named {
		kept := out[:0]
		for _, ac := range out {
			if ac.Key != provider.DefaultKey {
				kept = append(kept, ac)
			}
		}
		out = kept
	}
	return provider.AccountsWithDefault(out)
}

// providerNativeDir is the folder the CLI uses when run untouched: GROK_HOME or ~/.grok for
// grok, CODEX_HOME or ~/.codex for codex, the real home for agy. A seam for tests.
var providerNativeDir = func(id string) string {
	home := grokHome()
	if id == "agy" {
		return filepath.Clean(home)
	}
	env, dir := "GROK_HOME", ".grok"
	if id == "codex" {
		env, dir = "CODEX_HOME", ".codex"
	}
	if v := os.Getenv(env); v != "" {
		return provider.ExpandHome(home, v)
	}
	return filepath.Join(home, dir)
}

func sortedAcctKeys(m map[string]config.ProviderAccount) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// resolveProviderAccount finds account key ("" is the default) of grok, agy or codex in config.
func resolveProviderAccount(id, key string) (provider.AccountCfg, error) {
	cfg, _, _ := loadProviderConfig()
	return pickProviderAccount(cfg, id, key)
}

func pickProviderAccount(cfg config.Config, id, key string) (provider.AccountCfg, error) {
	if key == "" {
		key = provider.DefaultKey
	}
	list := providerAcctCfgs(cfg, id)
	if ac, ok := provider.FindAccount(list, key); ok {
		return ac, nil
	}
	var keys []string
	for _, a := range list {
		keys = append(keys, a.Key)
	}
	return provider.AccountCfg{}, fmt.Errorf("--account %q: no such %s account (have: %s); add one with `wy %s account add %s`",
		key, id, strings.Join(keys, ", "), id, key)
}

var accountKeyRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,23}$`)

const providerAccountUsage = `usage: wy %[1]s account add <key> [--home DIR]
       wy %[1]s account list

add registers a %[1]s login on this machine: it creates the account's folder (default
%[2]s) and records it as [providers.%[1]s.accounts.<key>] home. It never signs in: it prints
the command you run yourself. With --home %[3]s (the CLI's own folder) it creates nothing: it
names the login you already have, and "default" stays an alias of it. list shows every account with its folder and whether it is
signed in. Use an account with: wy %[1]s run --account <key> ...
`

// runProviderAccount is `wy grok account`, `wy agy account` and `wy codex account`.
func runProviderAccount(id string, args []string, stdout, stderr io.Writer) error {
	defHome, own := "~/.grok-<key>", "~/.grok"
	switch id {
	case "agy":
		defHome, own = "~/.agy-<key>", "~"
	case "codex":
		defHome, own = "~/.codex-<key>", "~/.codex"
	}
	usage := func(w io.Writer) { fmt.Fprintf(w, providerAccountUsage, id, defHome, own) }
	if len(args) == 0 {
		usage(stderr)
		return errUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		usage(stdout)
		return nil
	case "list":
		return runProviderAccountList(id, stdout)
	case "add":
		return runProviderAccountAdd(id, defHome, args[1:], stdout, stderr, usage)
	}
	fmt.Fprintf(stderr, "wy %s account: unknown subcommand %q\n", id, args[0])
	usage(stderr)
	return errUsage
}

func runProviderAccountAdd(id, defHome string, args []string, stdout, stderr io.Writer, usage func(io.Writer)) error {
	fs := flag.NewFlagSet(id+" account add", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var home string
	fs.StringVar(&home, "home", "", "the account's folder (default "+defHome+")")
	if err := fs.Parse(reorderFlags(args)); err != nil || fs.NArg() != 1 {
		usage(stderr)
		return errUsage
	}
	key := fs.Arg(0)
	if key == provider.DefaultKey {
		return badArg(errors.New(`"default" is the CLI's own login; pick another key`))
	}
	if !accountKeyRe.MatchString(key) {
		return badArg(fmt.Errorf("account key %q: use a-z, 0-9, - and _, at most 24 characters, starting with a letter or digit", key))
	}
	if home == "" {
		home = "~/." + id + "-" + key
	}
	if !(home == "~" || strings.HasPrefix(home, "~/") || strings.HasPrefix(home, "/")) {
		return badArg(fmt.Errorf("--home %q: want an absolute folder or one starting with ~/", home))
	}
	cfg, d, err := loadProviderConfig()
	if err != nil {
		return err
	}
	if _, ok := cfg.Provider(id).Accounts[key]; ok && cfg.Provider(id).Accounts[key].Home != "" {
		return badArg(fmt.Errorf("%s account %q already exists (%s)", id, key, cfg.Provider(id).Accounts[key].Home))
	}
	dir := provider.ExpandHome(grokHome(), home)
	own := dir == providerNativeDir(id)
	for _, other := range providerAcctCfgs(cfg, id) {
		if other.Home != "" && other.Home == dir {
			return badArg(fmt.Errorf("--home %s is already the folder of account %q", home, other.Key))
		}
		// The CLI's own folder is taken by a login that was named, never by the synthetic default.
		if own && other.Native() && other.Key != provider.DefaultKey {
			return badArg(fmt.Errorf("--home %s is the CLI's own folder, already named account %q", home, other.Key))
		}
	}
	if !own {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	if _, err := config.Update(d.Config.Path, d.State.Path, func(f *config.File) error {
		return f.Set("providers."+id+".accounts."+key+".home", []string{home})
	}); err != nil {
		return err
	}
	if own {
		fmt.Fprintf(stdout, "added %s account %q: it names the existing login in %s (nothing created, no sign-in needed)\n", id, key, dir)
		fmt.Fprintf(stdout, "\"default\" still works as an alias. Check it with `wy %s account list`, use it with `wy %s run --account %s ...`\n", id, id, key)
		return nil
	}
	fmt.Fprintf(stdout, "added %s account %q, folder %s\n", id, key, dir)
	switch id {
	case "grok":
		fmt.Fprintf(stdout, "sign in yourself (an interactive login only the account owner can do):\n  GROK_HOME=%s grok login --device-auth\n", dir)
	case "codex":
		fmt.Fprintf(stdout, "sign in yourself (an interactive login only the account owner can do):\n  CODEX_HOME=%s codex login\n", dir)
	default:
		fmt.Fprintf(stdout, "sign in yourself (an interactive login only the account owner can do):\n  HOME=%s agy\n", dir)
		fmt.Fprintln(stdout, "agy runs under that HOME, so its login, conversations and log live in "+dir+"/.gemini/antigravity-cli.")
	}
	fmt.Fprintf(stdout, "then check it with `wy %s account list` and use it with `wy %s run --account %s ...`\n", id, id, key)
	return nil
}

func runProviderAccountList(id string, stdout io.Writer) error {
	cfg, d, err := loadProviderConfig()
	if err != nil {
		return err
	}
	e := &setupEnv{dirs: d}
	registerProviders(e, cfg, nil)
	live := map[string]provider.Account{}
	if p, ok := provider.Get(provider.ID(id)); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if as, _ := p.Accounts(ctx); as != nil {
			for _, a := range as {
				live[a.Key] = a
			}
		}
	}
	if len(live) == 0 {
		fmt.Fprintf(stdout, "%s is not installed here (or disabled)\n", id)
	}
	for _, ac := range providerAcctCfgs(cfg, id) {
		home := ac.Home
		if home == "" {
			home = "(the CLI's own folder)"
		}
		state := "not signed in"
		a, ok := live[ac.Key]
		if !ok {
			state = "unknown"
		} else if a.SignedIn {
			state = "signed in"
			if a.Email != "" {
				state += " as " + a.Email
			} else if a.AuthNote != "" {
				state += ", " + a.AuthNote
			}
		}
		label := ""
		if ac.Label != "" {
			label = "  [" + ac.Label + "]"
		}
		fmt.Fprintf(stdout, "%-12s %s  %s%s\n", ac.Key, state, home, label)
	}
	return nil
}

// grokAccountEnv is the environment of a grok process for the account (nil: inherit).
func grokAccountEnv(ac provider.AccountCfg) []string { return grokprov.AccountEnv(nil, ac) }

// codexAccountEnv is the environment of a codex process for the account (nil: inherit).
func codexAccountEnv(ac provider.AccountCfg) []string { return codexprov.AccountEnv(nil, ac) }

// agyAccountEnv is the environment of an agy process for the account (nil: inherit).
func agyAccountEnv(ac provider.AccountCfg) []string { return agyprov.AccountEnv(nil, ac) }
