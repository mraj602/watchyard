package main

import (
	"context"
	"encoding/json"
	"time"

	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/paths"
	"github.com/mraj602/watchyard/internal/picker"
	"github.com/mraj602/watchyard/internal/provider"
	"github.com/mraj602/watchyard/internal/setup/model"
)

// offerReports reads the grok and agy reports (accounts, usage, models) like `wy providers`
// (a seam for tests). A provider that is disabled or not installed is left out.
var offerReports = func(ctx context.Context, cfg config.Config, dirs paths.Dirs, only string) []provider.Report {
	e := &setupEnv{home: grokHome(), dirs: dirs}
	enabled := registerProviders(e, cfg, func(context.Context) ([]model.Folder, error) { return nil, nil })
	var out []provider.Report
	for _, id := range []provider.ID{provider.Grok, provider.Agy} {
		if !enabled[id] || (only != "" && string(id) != only) {
			continue
		}
		p, ok := provider.Get(id)
		if !ok {
			continue
		}
		rep := provider.Gather(ctx, p, true, provider.GatherOptions{Models: true, Usage: true, Timeout: 15 * time.Second})
		if rep.Installed {
			out = append(out, rep)
		}
	}
	return out
}

// nextAlternatives is the "Also available for simpler work" entries: every signed-in grok
// and agy account (only: one provider), with or without a task kind.
func nextAlternatives(cfg config.Config, dirs paths.Dirs, s picker.Settings, kind, only string) []picker.Alternative {
	var in []picker.OfferInput
	for _, rep := range offerReports(context.Background(), cfg, dirs, only) {
		for _, ar := range rep.Accounts {
			a := picker.OfferInput{Provider: string(rep.ID), Account: ar.Account.Label, Email: ar.Account.Email,
				SignedIn: ar.Account.SignedIn, DefaultModel: cfg.Provider(string(rep.ID)).DefaultModel}
			if a.Account == "" {
				a.Account = ar.Account.Key
			}
			if ar.Reading != nil {
				for _, w := range ar.Reading.Windows {
					a.Windows = append(a.Windows, picker.OfferWindowIn{Group: w.Group, Span: w.Span, UsedPct: w.UsedPct, ResetsAt: w.ResetsAt, Estimate: w.Estimate})
				}
			}
			for _, m := range rep.Models {
				a.Models = append(a.Models, picker.OfferModelIn{ID: m.ID, Name: m.Name, Group: m.QuotaGroup, Default: m.Default, Hidden: m.Hidden})
			}
			in = append(in, a)
		}
	}
	return picker.BuildAlternatives(in, s, kind, cfg.Tasks.Kinds)
}

// nextProviderOffer is `wy account next --provider grok|agy` without --exec: that provider's
// entries, no Claude table, no lease.
func nextProviderOffer(e nextEnv, cfg config.Config, s picker.Settings, prov, kind string, asJSON bool) error {
	alts := nextAlternatives(cfg, e.dirs, s, kind, prov)
	if asJSON {
		b, err := json.MarshalIndent(struct {
			Provider     string               `json:"provider"`
			Picked       any                  `json:"picked"`
			Alternatives []picker.Alternative `json:"alternatives"`
		}{prov, nil, alts}, "", "  ")
		if err != nil {
			return err
		}
		_, err = e.stdout.Write(append(b, '\n'))
		return err
	}
	picker.WriteProviderOffer(e.stdout, prov, alts, e.now())
	return nil
}
