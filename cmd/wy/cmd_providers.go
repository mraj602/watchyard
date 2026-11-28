package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/mraj602/watchyard/internal/agycli"
	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/provider"
	agyprov "github.com/mraj602/watchyard/internal/provider/agy"
	claudeprov "github.com/mraj602/watchyard/internal/provider/claude"
	grokprov "github.com/mraj602/watchyard/internal/provider/grok"
	"github.com/mraj602/watchyard/internal/setup/model"
)

// agyLocate finds agy (a seam for tests, like grokLocate).
var agyLocate = agycli.Locate

const providersUsage = `usage: wy providers [--json]

Lists the agent CLIs Watchyard knows on this machine (claude, grok, agy): whether each is
installed and enabled, its accounts, plan usage, models and browser links. Local only; no
hub is needed. Settings live in config [providers.<id>] (docs/providers.md).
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
	gp := &grokprov.Provider{Home: home, Bin: gr.Bin, State: grokHost().State, OpenBase: gr.OpenURL,
		Default: gr.DefaultModel, Locate: func(h string) (string, error) { return grokLocate(h) }}
	if a, ok := gr.Accounts["default"]; ok {
		gp.Label, gp.Colour = a.Label, a.Colour
	}
	provider.Register(gp)

	ag := cfg.Provider("agy")
	enabled[provider.Agy] = ag.Enabled
	ap := &agyprov.Provider{Home: home, Bin: ag.Bin, OpenBase: ag.OpenURL, Default: ag.DefaultModel,
		RemoteControl: ag.RemoteControl, TTL: ag.UsagePoll,
		Locate: func(h string) (string, error) { return agyLocate(h) }}
	if ag.UsagePoll > 0 {
		ap.CacheDir = filepath.Join(e.dirs.State.Path, "providers")
	} else {
		ap.TTL = -1 // usage_poll 0: every call asks agy
	}
	if a, ok := ag.Accounts["default"]; ok {
		ap.Label, ap.Colour = a.Label, a.Colour
	}
	provider.Register(ap)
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

func runProviders(args []string, stdout, stderr io.Writer) error {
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
