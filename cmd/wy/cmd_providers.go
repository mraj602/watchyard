package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/agycli"
	"github.com/mraj602/watchyard/internal/codexcli"
	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/provider"
	agyprov "github.com/mraj602/watchyard/internal/provider/agy"
	claudeprov "github.com/mraj602/watchyard/internal/provider/claude"
	codexprov "github.com/mraj602/watchyard/internal/provider/codex"
	grokprov "github.com/mraj602/watchyard/internal/provider/grok"
	"github.com/mraj602/watchyard/internal/setup/model"
)

// agyLocate finds agy (a seam for tests, like grokLocate).
var agyLocate = agycli.Locate

// codexLocate finds codex (a seam for tests).
var codexLocate = codexcli.Locate

const providersUsage = `usage: wy providers [--json]
       wy providers web-reading --provider grok --account <key> --stdin [--json]

Lists the agent CLIs Watchyard knows on this machine (claude, grok, agy, codex): whether each is
installed and enabled, its accounts, plan usage, models and browser links. Local only; no
hub is needed. Settings live in config [providers.<id>] (docs/providers.md).

web-reading stores the grok.com rate limits the desktop app read inside a Grok tab (JSON on
stdin, at most 16 KiB: at, windows[key, label, span, used_pct, resets_at, remaining, total],
note) for a configured grok account or "default"; wy providers and wy account list then show
them for 30 minutes. Only those fields are kept.
`

// providerConfig reads config, falling back to the defaults.
func providerConfig(e *setupEnv) config.Config {
	cfg := config.Defaults()
	if cf, err := config.Load(e.dirs.Config.Path); err == nil {
		cfg, _ = cf.Typed()
	}
	return cfg
}

// registerProviders fills the process registry from config. folders is what setup detection
// found (the Claude accounts); it is asked only when a Claude report needs it.
func registerProviders(e *setupEnv, cfg config.Config, folders func(context.Context) ([]model.Folder, error)) map[provider.ID]bool {
	provider.Reset()
	enabled := map[provider.ID]bool{}
	home := grokHome()
	cl := cfg.Provider("claude")
	enabled[provider.Claude] = cl.Enabled
	labels, colours := map[string]string{}, map[string]string{}
	for k, a := range cl.Accounts {
		labels[k], colours[k] = a.Label, a.Colour
	}
	bin := e.claude
	if cl.Bin != "" {
		bin = cl.Bin
	}
	provider.Register(&claudeprov.Provider{Bin: bin, StateDir: e.dirs.State.Path, OpenBase: cl.OpenURL,
		Folders: folders, Labels: labels, Colours: colours})

	gr := cfg.Provider("grok")
	enabled[provider.Grok] = gr.Enabled
	gp := &grokprov.Provider{WebDir: filepath.Join(e.dirs.State.Path, "providers"), Home: home, Bin: gr.Bin, State: grokHost().State, OpenBase: gr.OpenURL,
		Default: gr.DefaultModel, Accts: providerAcctCfgs(cfg, "grok"), Locate: func(h string) (string, error) { return grokLocate(h) }}
	provider.Register(gp)

	ag := cfg.Provider("agy")
	enabled[provider.Agy] = ag.Enabled
	ap := &agyprov.Provider{Home: home, Bin: ag.Bin, OpenBase: ag.OpenURL, Default: ag.DefaultModel,
		Accts: providerAcctCfgs(cfg, "agy"), RemoteControl: ag.RemoteControl, TTL: ag.UsagePoll,
		Locate: func(h string) (string, error) { return agyLocate(h) }}
	if ag.UsagePoll > 0 {
		ap.CacheDir = filepath.Join(e.dirs.State.Path, "providers")
	} else {
		ap.TTL = -1 // usage_poll 0: every call asks agy
	}
	provider.Register(ap)

	cx := cfg.Provider("codex")
	enabled[provider.Codex] = cx.Enabled
	xp := &codexprov.Provider{Home: home, Bin: cx.Bin, OpenBase: cx.OpenURL, Default: cx.DefaultModel,
		Accts: providerAcctCfgs(cfg, "codex"), TTL: cx.UsagePoll,
		Locate: func(h string) (string, error) { return codexLocate(h) }}
	if cx.UsagePoll > 0 {
		xp.CacheDir = filepath.Join(e.dirs.State.Path, "providers")
	} else {
		xp.TTL = -1 // usage_poll 0: every call asks codex
	}
	provider.Register(xp)
	return enabled
}

// gatherProviders reports every registered provider.
func gatherProviders(ctx context.Context, enabled map[provider.ID]bool, o provider.GatherOptions) []provider.Report {
	out := []provider.Report{}
	for _, p := range provider.All() {
		out = append(out, provider.Gather(ctx, p, enabled[p.ID()], o))
	}
	return out
}

// webReadingStdin and webReadingNow are test seams of `wy providers web-reading`.
var (
	webReadingStdin io.Reader = os.Stdin
	webReadingNow             = time.Now
)

// runWebReading is `wy providers web-reading`: validate the grok.com limits on stdin and keep
// them for the account (grok's Usage merges them, docs/providers.md).
func runWebReading(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("providers web-reading", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, providersUsage) }
	prov := fs.String("provider", "", "provider (only grok)")
	acct := fs.String("account", "", "account key of that provider, or default")
	useStdin := fs.Bool("stdin", false, "read the reading as JSON on stdin")
	asJSON := fs.Bool("json", false, "machine output on stdout")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return errUsage
	}
	if fs.NArg() > 0 || !*useStdin || *acct == "" {
		fmt.Fprint(stderr, providersUsage)
		return errUsage
	}
	if *prov != string(provider.Grok) {
		return fmt.Errorf("web-reading: provider %q is not supported (only grok)", *prov)
	}
	if !grokprov.ValidWebAccount(*acct) {
		return fmt.Errorf("web-reading: bad account key %q", *acct)
	}
	e, err := newSetupEnv(stdout, stderr)
	if err != nil {
		return err
	}
	ac, ok := provider.FindAccount(providerAcctCfgs(providerConfig(e), "grok"), *acct)
	if !ok {
		return fmt.Errorf("web-reading: no grok account %q (see wy account list)", *acct)
	}
	rd, err := grokprov.ParseWebReading(webReadingStdin)
	if err != nil {
		return fmt.Errorf("web-reading: %w", err)
	}
	if now := webReadingNow(); rd.At.After(now.Add(5 * time.Minute)) {
		rd.At = now.UTC() // a clock running ahead must not keep a reading fresh
	}
	if err := grokprov.WriteWebReading(filepath.Join(e.dirs.State.Path, "providers"), ac.Key, rd); err != nil {
		return fmt.Errorf("web-reading: %w", err)
	}
	if *asJSON {
		return writeJSON(stdout, map[string]bool{"ok": true})
	}
	fmt.Fprintf(stdout, "stored %d grok.com limit window(s) for grok account %s\n", len(rd.Windows), ac.Key)
	return nil
}

func runProviders(args []string, stdout, stderr io.Writer) error {
	if len(args) > 0 && args[0] == "web-reading" {
		return runWebReading(args[1:], stdout, stderr)
	}
	fs := flag.NewFlagSet("providers", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, providersUsage) }
	asJSON := fs.Bool("json", false, "machine output on stdout")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return errUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprint(stderr, providersUsage)
		return errUsage
	}
	e, err := newSetupEnv(stdout, stderr)
	if err != nil {
		return err
	}
	ctx := context.Background()
	enabled := registerProviders(e, providerConfig(e), func(ctx context.Context) ([]model.Folder, error) {
		st, err := e.detect(ctx, "")
		return st.Folders, err
	})
	reps := gatherProviders(ctx, enabled, provider.GatherOptions{Models: true, Usage: true, Sessions: true})
	if *asJSON {
		return writeJSON(stdout, reps)
	}
	printProviders(stdout, reps)
	return nil
}

func printProviders(w io.Writer, reps []provider.Report) {
	for _, r := range reps {
		state := "not installed"
		switch {
		case !r.Enabled:
			state = "disabled"
		case r.Installed:
			state = "installed " + r.Install.Bin
			if r.Install.Version != "" {
				state += " (" + r.Install.Version + ")"
			}
		}
		fmt.Fprintf(w, "%-7s %s\n", r.ID, state)
		for _, a := range r.Accounts {
			who := a.Email
			if who == "" {
				who = a.UserID
			}
			if who == "" {
				who = "-"
			}
			login := "signed in"
			if !a.SignedIn {
				login = "not signed in"
			}
			if a.AuthNote != "" {
				login += " (" + a.AuthNote + ")"
			}
			fmt.Fprintf(w, "  %-12s %-10s %s, %s\n", a.Key, a.Label, who, login)
			fmt.Fprintf(w, "    usage  %s\n", provider.Summary(a.Reading))
			if a.OpenURL != "" {
				fmt.Fprintf(w, "    open   %s\n", a.OpenURL)
			}
		}
		if len(r.Models) > 0 {
			ids := make([]string, 0, len(r.Models))
			for _, m := range r.Models {
				id := m.ID
				if m.Default {
					id += " (default)"
				}
				ids = append(ids, id)
			}
			fmt.Fprintf(w, "  models %s\n", strings.Join(ids, ", "))
		}
		for _, x := range r.Errors {
			fmt.Fprintf(w, "  error  %s\n", x)
		}
	}
}

// providerAccountLines is the text-mode tail of `wy account list`: every provider other than
// Claude (whose folders are listed above it) that is enabled and installed, one line per
// account and one per session Watchyard ran on it. Grok's lines are worded as before.
func providerAccountLines(ctx context.Context, w io.Writer, enabled map[provider.ID]bool) {
	for _, p := range provider.All() {
		if p.ID() == provider.Claude || !enabled[p.ID()] {
			continue
		}
		rep := provider.Gather(ctx, p, true, provider.GatherOptions{Usage: true, Sessions: true})
		if !rep.Installed {
			continue
		}
		ln, _ := p.(provider.Liner)
		for _, a := range rep.Accounts {
			colour := a.Colour
			if colour == "" {
				colour = "-"
			}
			sum := provider.Summary(a.Reading)
			if ln != nil && a.Reading != nil {
				sum = ln.AccountLine(*a.Reading)
			}
			fmt.Fprintf(w, "%-10s %-8s %-12s %-10s %s\n", a.Label, colour, "(not Claude)", "-", sum)
			for _, s := range a.Sessions {
				name := s.Name
				if name == "" {
					name = s.ID
				}
				line := fmt.Sprintf("%d turns, %d tokens", s.Turns, s.TotalTokens)
				if ln != nil {
					line = ln.SessionLine(s)
				}
				fmt.Fprintf(w, "  %-8s %s\n", name, line)
			}
		}
	}
}

// accountListJSON is `wy account list --providers --json`.
type accountListJSON struct {
	Folders   []model.Folder    `json:"folders"`
	Providers []provider.Report `json:"providers"`
}
