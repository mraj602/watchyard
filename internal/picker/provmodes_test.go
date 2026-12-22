package picker

import (
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/config"
)

func agyIn(acct string, used float64, job float64) OfferInput {
	return OfferInput{Provider: "agy", Account: acct, SignedIn: true,
		Windows: []OfferWindowIn{
			{Group: "Gemini Models", Span: "5h", UsedPct: pf(used)},
			{Group: "Gemini Models", Span: "weekly", UsedPct: pf(10)}},
		Models: []OfferModelIn{{ID: "gemini-x", Group: "Gemini Models", Default: true}},
		JobPct: map[string]float64{"Gemini Models": job}}
}

func modeSettings(m map[string]config.NextAccount) Settings { return Settings{Accounts: m} }

func TestProviderOffRemovesAccount(t *testing.T) {
	s := modeSettings(map[string]config.NextAccount{"agy-1": {Mode: "off"}})
	a := BuildAlternatives([]OfferInput{agyIn("agy-1", 0, 0)}, s, "", nil)[0]
	if a.Usable || !a.off || a.RunCommand != "" || len(a.Models) != 0 {
		t.Errorf("%+v", a)
	}
	if _, err := PickProviderAccount([]Alternative{a}, "agy", "agy-1", time.Now()); err == nil {
		t.Error("named off account must be refused")
	}
	if _, err := PickProviderAccount([]Alternative{a}, "agy", "", time.Now()); err == nil {
		t.Error("off account must not be auto-picked")
	}
}

func TestProtectedCapAndProjection(t *testing.T) {
	s := modeSettings(map[string]config.NextAccount{"agy-1": {Mode: "protected"}})
	under := BuildAlternatives([]OfferInput{agyIn("agy-1", 40, 10)}, s, "", nil)[0]
	if !under.Usable || len(under.Caps) != 2 || under.Caps[0].CapPct != 60 {
		t.Errorf("%+v", under)
	}
	over := BuildAlternatives([]OfferInput{agyIn("agy-1", 55, 10)}, s, "", nil)[0]
	if over.Usable || !strings.Contains(over.NotUsable, "cap") || !over.Caps[0].Over {
		t.Errorf("projected over cap should not be offered: %+v", over)
	}
	plain := BuildAlternatives([]OfferInput{agyIn("agy-1", 55, 10)}, Settings{}, "", nil)[0]
	if !plain.Usable || len(plain.Caps) != 0 {
		t.Errorf("normal account has no cap: %+v", plain)
	}
}

func TestGrokCapNote(t *testing.T) {
	s := modeSettings(map[string]config.NextAccount{"grok-1": {Cap5h: 50}})
	a := BuildAlternatives([]OfferInput{{Provider: "grok", Account: "grok-1", SignedIn: true}}, s, "", nil)[0]
	if !a.Usable || a.CapNote == "" || len(a.Caps) != 0 {
		t.Errorf("%+v", a)
	}
}

func TestPickProviderAccountOrder(t *testing.T) {
	now := time.Now()
	s := modeSettings(map[string]config.NextAccount{"agy-1": {Mode: "protected"}})
	alts := BuildAlternatives([]OfferInput{agyIn("agy-1", 0, 0), agyIn("agy-2", 30, 0)}, s, "", nil)
	if p, err := PickProviderAccount(alts, "agy", "", now); err != nil || p.Account != "agy-2" {
		t.Errorf("unprotected first: %+v %v", p, err)
	}
	if p, err := PickProviderAccount(alts, "agy", "agy-1", now); err != nil || p.Account != "agy-1" {
		t.Errorf("named protected: %+v %v", p, err)
	}
	// only the protected one fits
	alts = BuildAlternatives([]OfferInput{agyIn("agy-1", 0, 0), agyIn("agy-2", 100, 0)}, s, "", nil)
	if p, err := PickProviderAccount(alts, "agy", "", now); err != nil || p.Account != "agy-1" {
		t.Errorf("protected fallback: %+v %v", p, err)
	}
	// drain wins over room
	d := now.Add(time.Hour)
	in2 := agyIn("agy-2", 30, 0)
	in2.HubDrain = &d
	alts = BuildAlternatives([]OfferInput{agyIn("agy-1", 0, 0), in2}, Settings{}, "", nil)
	if p, _ := PickProviderAccount(alts, "agy", "", now); p.Account != "agy-2" {
		t.Errorf("drain: %+v", p)
	}
}
