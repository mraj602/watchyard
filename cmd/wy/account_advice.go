package main

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/paths"
	"github.com/mraj602/watchyard/internal/picker"
	"github.com/mraj602/watchyard/internal/provider"
	"github.com/mraj602/watchyard/internal/setup/model"
)

// adviceFacts is what is known about the provider accounts besides the job records: which
// accounts exist (provider to account keys) and the room left on each, keyed "provider/account".
type adviceFacts struct {
	Accounts map[string][]string
	Room     map[string]float64
}

// adviceProviderFacts reads the grok, agy and codex accounts and their usage (a seam for tests).
// An account without a reading still gets a row; it just has no room figure.
var adviceProviderFacts = func(ctx context.Context, cfg config.Config, dirs paths.Dirs, only string) adviceFacts {
	f := adviceFacts{Accounts: map[string][]string{}, Room: map[string]float64{}}
	e := &setupEnv{home: grokHome(), dirs: dirs}
	enabled := registerProviders(e, cfg, func(context.Context) ([]model.Folder, error) { return nil, nil })
	for _, id := range []provider.ID{provider.Grok, provider.Agy, provider.Codex} {
		if !enabled[id] || (only != "" && string(id) != only) {
			continue
		}
		p, ok := provider.Get(id)
		if !ok {
			continue
		}
		rep := provider.Gather(ctx, p, true, provider.GatherOptions{Usage: true, Timeout: 10 * time.Second})
		if !rep.Installed {
			continue
		}
		for _, ar := range rep.Accounts {
			f.Accounts[string(id)] = append(f.Accounts[string(id)], ar.Account.Key)
			if r, ok := readingRoom(ar.Reading); ok {
				f.Room[string(id)+"/"+ar.Account.Key] = r
			}
		}
	}
	return f
}

// readingRoom is the remaining percent of the tightest measured plan window of a reading.
func readingRoom(r *provider.Reading) (float64, bool) {
	if r == nil || !r.Known {
		return 0, false
	}
	tight, found := 100.0, false
	for _, w := range r.Windows {
		if w.Estimate || w.UsedPct == nil {
			continue
		}
		if left := 100 - *w.UsedPct; !found || left < tight {
			tight, found = left, true
		}
	}
	if tight < 0 {
		tight = 0
	}
	return tight, found
}

// buildAdvice lists, for one task kind, a row per provider, account and model that has jobs
// in the window, plus a row with no figures for each known account of an enabled provider
// that has none. Facts only: no ranking. room is the remaining percent of the tightest
// window, keyed "provider/account", where it is known; accounts lists the account keys of
// each provider (jobs recorded under another key are listed too).
func buildAdvice(cfg config.Config, records []jobs.Outcome, kind, provider string, accounts map[string][]string, room map[string]float64, now time.Time) (*picker.Advice, error) {
	label := cfg.Tasks.Window
	if label == "" {
		label = "30d"
	}
	w, err := config.ParseTaskWindow(label)
	if err != nil {
		return nil, err
	}
	ms := int(cfg.Tasks.MinSamples)
	m := jobs.Measure(records, jobs.MeasureOptions{Window: w, WindowLabel: label, MinSamples: ms, Now: now})
	a := &picker.Advice{TaskKind: kind, Window: m.Window, MinSamples: m.MinSamples, Quality: "unknown",
		SortedBy: picker.AdviceSortedBy, Options: []picker.AdviceOption{}}
	seen := map[string]bool{}
	for _, g := range m.Groups {
		if g.TaskKind != kind || (provider != "" && g.Provider != provider) {
			continue
		}
		o := picker.AdviceOption{Provider: g.Provider, Account: g.Account, Model: g.Model, N: g.N, PassRate: g.PassRate,
			MedianCostUSD: g.MedianCostUSD, LaneN: g.LaneN, BenchN: g.BenchN}
		if g.MedianDurationS != nil {
			v := *g.MedianDurationS / 60
			o.MedianMinutes = &v
		}
		a.Options = append(a.Options, o)
		seen[g.Provider+"/"+g.Account] = true
	}
	for _, id := range config.ProviderIDs {
		if (provider != "" && id != provider) || !cfg.Provider(id).Enabled {
			continue
		}
		keys := accounts[id]
		if len(keys) == 0 {
			keys = []string{config.DefaultAccount}
		}
		for _, k := range keys {
			if seen[id+"/"+k] {
				continue
			}
			a.Options = append(a.Options, picker.AdviceOption{Provider: id, Account: k, Model: cfg.Provider(id).DefaultModel})
		}
	}
	for i := range a.Options {
		if r, ok := room[a.Options[i].Provider+"/"+a.Options[i].Account]; ok {
			v := r
			a.Options[i].Room = &v
		}
	}
	sort.SliceStable(a.Options, func(i, j int) bool {
		x, y := a.Options[i], a.Options[j]
		if x.Provider != y.Provider {
			return x.Provider < y.Provider
		}
		if x.Account != y.Account {
			return x.Account < y.Account
		}
		return x.Model < y.Model
	})
	return a, nil
}

// claudeAdvice adds the Claude accounts to facts: one per ranked folder (by label) that is
// eligible, with the room left on its tightest window where it has a reading.
func claudeAdvice(f *adviceFacts, ranked []picker.Ranked) {
	for _, r := range ranked {
		f.Accounts["claude"] = append(f.Accounts["claude"], r.Label)
		if !r.Eligible || len(r.Windows) == 0 {
			continue
		}
		tight := 100.0
		for _, p := range r.Windows {
			if left := 100 - p.Now; left < tight {
				tight = left
			}
		}
		if tight < 0 {
			tight = 0
		}
		f.Room["claude/"+r.Label] = tight
	}
}

// handOffProvider reports whether id is a non-Claude provider a job can be handed to.
func handOffProvider(id string) bool { return nextLaunchers[id] != nil }

// nextLaunchers start a non-Claude provider job (seams for tests).
var nextLaunchers = map[string]func(args []string, stdout, stderr io.Writer) error{
	"grok":  runGrokRun,
	"agy":   runAgyRun,
	"codex": runCodexRun,
}

// checkNextAdviceFlags validates --task-kind and --provider against config.
func checkNextAdviceFlags(cfg config.Config, kind, provider string) error {
	if kind != "" && !cfg.ValidTaskKind(kind) {
		return fmt.Errorf("unknown task kind %q; configured kinds: %s (wy config set tasks.kinds ...)",
			kind, strings.Join(cfg.Tasks.Kinds, ", "))
	}
	if provider != "" {
		ok := false
		for _, id := range config.ProviderIDs {
			ok = ok || id == provider
		}
		if !ok {
			return fmt.Errorf("unknown provider %q (want %s)", provider, strings.Join(config.ProviderIDs, ", "))
		}
	}
	return nil
}
