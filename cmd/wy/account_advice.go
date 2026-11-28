package main

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/picker"
)

// buildAdvice lists, for one task kind, a row per provider and model that has jobs in the
// window, plus a row of zeros for each enabled provider with none. Facts only: no ranking.
// room is the remaining percent of the tightest window, by provider, where it is known.
func buildAdvice(cfg config.Config, records []jobs.Outcome, kind, provider string, room map[string]float64, now time.Time) (*picker.Advice, error) {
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
		o := picker.AdviceOption{Provider: g.Provider, Model: g.Model, N: g.N, PassRate: g.PassRate,
			MedianCostUSD: g.MedianCostUSD, LaneN: g.LaneN, BenchN: g.BenchN}
		if g.MedianDurationS != nil {
			v := *g.MedianDurationS / 60
			o.MedianMinutes = &v
		}
		a.Options = append(a.Options, o)
		seen[g.Provider] = true
	}
	for _, id := range config.ProviderIDs {
		if seen[id] || (provider != "" && id != provider) || !cfg.Provider(id).Enabled {
			continue
		}
		a.Options = append(a.Options, picker.AdviceOption{Provider: id, Model: cfg.Provider(id).DefaultModel})
	}
	for i := range a.Options {
		if r, ok := room[a.Options[i].Provider]; ok {
			v := r
			a.Options[i].Room = &v
		}
	}
	sort.SliceStable(a.Options, func(i, j int) bool {
		x, y := a.Options[i], a.Options[j]
		if x.Provider != y.Provider {
			return x.Provider < y.Provider
		}
		return x.Model < y.Model
	})
	return a, nil
}

// claudeRoom is the remaining percent of the tightest window of the eligible Claude account
// with the most room, or false when no eligible account has a reading.
func claudeRoom(ranked []picker.Ranked) (float64, bool) {
	best, found := 0.0, false
	for _, r := range ranked {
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
		if !found || tight > best {
			best, found = tight, true
		}
	}
	return best, found
}

// nextLaunchers start a non-Claude provider job (seams for tests).
var nextLaunchers = map[string]func(args []string, stdout, stderr io.Writer) error{
	"grok": runGrokRun,
	"agy":  runAgyRun,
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
		if kind == "" {
			return fmt.Errorf("--provider needs --task-kind")
		}
	}
	return nil
}
