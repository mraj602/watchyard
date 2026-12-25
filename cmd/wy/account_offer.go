package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/client"
	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/paths"
	"github.com/mraj602/watchyard/internal/picker"
	"github.com/mraj602/watchyard/internal/provider"
	agyprov "github.com/mraj602/watchyard/internal/provider/agy"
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

// providerHubSeats reads the owner's modes and drains of grok and agy seats from the hub with
// this machine's token (a seam for tests). Best effort: no hub, no token or no answer is no
// hub settings, never an error (the local next.accounts settings still apply).
var providerHubSeats = func(cfg config.Config, dirs paths.Dirs, now time.Time) []picker.ProviderSeat {
	if cfg.Hub.URL == "" {
		return nil
	}
	if _, _, err := client.CheckURL(cfg.Hub.URL, cfg.Hub.InsecureLAN); err != nil {
		return nil
	}
	tok, err := client.ReadToken(dirs.State.Path)
	if err != nil {
		return nil
	}
	tr, err := client.DialTransport(cfg.Hub.Dial)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), nextHubTimeout)
	defer cancel()
	seats, _ := picker.HubClient{URL: cfg.Hub.URL, Token: tok, HTTP: &http.Client{Transport: tr, Timeout: nextHubTimeout}}.FetchProviderSeats(ctx, now)
	return seats
}

// hubSeatFor finds the hub seat of a provider account by account key (seat keys are
// "<provider>:<id>"), label or id.
func hubSeatFor(seats []picker.ProviderSeat, prov, key, label string) *picker.ProviderSeat {
	for i, s := range seats {
		if s.Provider != prov {
			continue
		}
		acct := strings.TrimPrefix(s.Account, prov+":")
		if acct == key || acct == label || s.Label == label && label != "" || s.ID == key {
			return &seats[i]
		}
	}
	return nil
}

// nextAlternatives is the "Also available for simpler work" entries: every signed-in grok
// and agy account (only: one provider), with or without a task kind.
func nextAlternatives(cfg config.Config, dirs paths.Dirs, s picker.Settings, kind, only string, now time.Time) []picker.Alternative {
	var in []picker.OfferInput
	jobPct := recentJobPct(dirs.State.Path, now)
	var hubSeats []picker.ProviderSeat
	hubRead := false
	for _, rep := range offerReports(context.Background(), cfg, dirs, only) {
		for _, ar := range rep.Accounts {
			a := picker.OfferInput{Provider: string(rep.ID), Account: ar.Account.Label, Key: ar.Account.Key, Email: ar.Account.Email,
				SignedIn: ar.Account.SignedIn, DefaultModel: cfg.Provider(string(rep.ID)).DefaultModel}
			if a.Account == "" {
				a.Account = ar.Account.Key
			}
			if ar.Reading != nil {
				for _, w := range ar.Reading.Windows {
					a.Windows = append(a.Windows, picker.OfferWindowIn{Group: w.Group, Span: w.Span, UsedPct: w.UsedPct, ResetsAt: w.ResetsAt, Estimate: w.Estimate})
				}
			}
			if ar.Account.SignedIn && !hubRead {
				hubSeats, hubRead = providerHubSeats(cfg, dirs, now), true
			}
			if hs := hubSeatFor(hubSeats, a.Provider, ar.Account.Key, a.Account); hs != nil {
				a.SeatID, a.HubMode, a.HubDrain = hs.ID, hs.Mode, hs.DrainUntil
			}
			// Jobs are recorded under the account key, not the label.
			a.JobPct = jobPct[string(rep.ID)+"/"+ar.Account.Key]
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
func nextProviderOffer(e nextEnv, cfg config.Config, s picker.Settings, prov, kind, account string, asJSON, explain bool) error {
	alts := nextAlternatives(cfg, e.dirs, s, kind, prov, e.now())
	if account != "" { // --account: that account only (setup.md 8.5, Flags)
		var named []picker.Alternative
		for _, a := range alts {
			if a.Account == account || a.Key == account { // the names --exec takes
				named = append(named, a)
			}
		}
		if len(named) == 0 {
			return fmt.Errorf("%w %s account %q", errNoProviderAccount, prov, account)
		}
		alts = named
	}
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
	picker.WriteProviderOffer(e.stdout, prov, alts, e.now(), explain)
	return nil
}

var errNoProviderAccount = errors.New("no signed-in")

// recentJobPct is the usual 5-hour quota one agy job of each account uses, per quota group, in
// percentage points: the median quota_pct of its recorded jobs in the last 7 days. Only agy
// jobs count (grok has no plan window). It is the burn signal for the projection in the offer.
func recentJobPct(stateDir string, now time.Time) map[string]map[string]float64 {
	list, err := jobs.Open(stateDir).List()
	if err != nil {
		return nil
	}
	by := map[string]map[string][]float64{}
	for _, o := range list {
		if o.Provider != "agy" || o.QuotaPct == nil || *o.QuotaPct <= 0 || now.Sub(o.StartedAt) > 7*24*time.Hour {
			continue
		}
		k, g := "agy/"+o.Account, agyprov.QuotaGroup(o.Model)
		if by[k] == nil {
			by[k] = map[string][]float64{}
		}
		by[k][g] = append(by[k][g], *o.QuotaPct)
	}
	out := map[string]map[string]float64{}
	for k, groups := range by {
		out[k] = map[string]float64{}
		for g, v := range groups {
			sort.Float64s(v)
			m := v[len(v)/2]
			if len(v)%2 == 0 {
				m = (v[len(v)/2-1] + v[len(v)/2]) / 2
			}
			out[k][g] = m
		}
	}
	return out
}
