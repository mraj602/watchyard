package picker

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func pf(v float64) *float64 { return &v }

func offerNow() time.Time { return time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC) }

func TestBuildAlternativesGrokHasNoLimitInfo(t *testing.T) {
	alts := BuildAlternatives([]OfferInput{
		{Provider: "grok", Account: "grok-1", SignedIn: true,
			Windows: []OfferWindowIn{{Span: "5h", Estimate: true, UsedPct: nil}},
			Models:  []OfferModelIn{{ID: "grok-4.7"}, {ID: "grok-4.7-build-fast"}}},
		{Provider: "grok", Account: "grok-2", SignedIn: false},
	}, Settings{}, "", nil)
	if len(alts) != 1 {
		t.Fatalf("signed-out account listed: %+v", alts)
	}
	a := alts[0]
	if a.LimitNote != NoLimitInfo || len(a.Windows) != 0 || !a.Usable {
		t.Errorf("%+v", a)
	}
	if a.Models[0].ID != "grok-4.7-build-fast" {
		t.Errorf("fast model not first: %+v", a.Models)
	}
	if !strings.Contains(a.RunCommand, "wy grok run --account grok-1") || a.RecordWith != "--task-kind <kind>" {
		t.Errorf("run %q record %q", a.RunCommand, a.RecordWith)
	}
}

func TestBuildAlternativesAgyRoomAndNotUsable(t *testing.T) {
	reset := offerNow().Add(time.Hour)
	in := func(used float64) []OfferInput {
		return []OfferInput{{Provider: "agy", Account: "agy-1", SignedIn: true,
			Windows: []OfferWindowIn{
				{Group: "Gemini Models", Span: "5h", UsedPct: pf(used), ResetsAt: &reset},
				{Group: "Gemini Models", Span: "weekly", UsedPct: pf(used)}},
			Models: []OfferModelIn{
				{ID: "gemini-4-hydrogen-high", Group: "Gemini Models", Default: true},
				{ID: "gemini-3.8-flash-low", Group: "Gemini Models"}}}}
	}
	a := BuildAlternatives(in(40), Settings{}, "bounded-fix", nil)[0]
	if !a.Usable || len(a.Windows) != 2 || a.Windows[0].RoomPct != 60 {
		t.Errorf("%+v", a)
	}
	if a.Models[0].ID != "gemini-3.8-flash-low" || !a.Models[1].Default {
		t.Errorf("model order %+v", a.Models)
	}
	if !strings.Contains(a.RunCommand, "--task-kind bounded-fix") {
		t.Errorf("run %q", a.RunCommand)
	}
	full := BuildAlternatives(in(100), Settings{}, "", nil)[0]
	if full.Usable || full.NotUsable == "" || full.Models[0].Usable {
		t.Errorf("full account: %+v", full)
	}
}

func TestWriteAlternativesHeadings(t *testing.T) {
	alts := BuildAlternatives([]OfferInput{{Provider: "grok", Account: "grok-1", SignedIn: true}}, Settings{}, "", []string{"bounded-fix"})
	var b bytes.Buffer
	WriteAlternatives(&b, alts, offerNow(), nil, false, false)
	if !strings.Contains(b.String(), "Also available for simpler work (never picked automatically):") ||
		!strings.Contains(b.String(), OfferGuidance) || !strings.Contains(b.String(), NoLimitInfo) {
		t.Errorf("%s", b.String())
	}
	b.Reset()
	until := offerNow().Add(90 * time.Minute)
	WriteAlternatives(&b, alts, offerNow(), &until, true, false)
	if !strings.Contains(b.String(), "Claude is full until ") || !strings.Contains(b.String(), "consider handing this to one of these") {
		t.Errorf("%s", b.String())
	}
	b.Reset()
	WriteAlternatives(&b, nil, offerNow(), nil, false, false)
	if b.Len() != 0 {
		t.Errorf("empty section printed: %q", b.String())
	}
}

// An agy account's kind is worded exactly as a Claude row's: the same KindText.
func TestAlternativeKindMatchesClaudeWording(t *testing.T) {
	s := Settings{Proposed: map[string]string{"agy-1": "protected"}}
	pol, _ := s.PolicyFor(Candidate{Label: "agy-1"})
	want := KindText(Ranked{Label: "agy-1", LoggedIn: true, Mode: pol.Mode, ModeFrom: pol.ModeFrom, policy: pol, Kind: laneKind(pol)})
	a := BuildAlternatives([]OfferInput{{Provider: "agy", Account: "agy-1", SignedIn: true}}, s, "", nil)[0]
	if a.Kind != want {
		t.Errorf("kind %q want %q", a.Kind, want)
	}
}
