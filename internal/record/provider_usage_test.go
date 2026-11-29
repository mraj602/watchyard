package record

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/provider"
)

func TestSeatProvider(t *testing.T) {
	if p := SeatProvider(ProviderSeat("grok", "u0123")); p != "grok" {
		t.Fatalf("grok seat: %q", p)
	}
	b, _ := json.Marshal("grok")
	for name, s := range map[string]*Seat{
		"nil":       nil,
		"plain":     {Account: "3f1c0000-0000-4000-8000-000000000001", Org: "org-1"},
		"wrong org": {Account: "grok:u1", Org: "org-1", Extra: Extra{SeatProviderKey: b}},
		"no prefix": {Account: "u1", Org: "grok", Extra: Extra{SeatProviderKey: b}},
		"claude":    {Account: "claude:u1", Org: "claude", Extra: Extra{SeatProviderKey: json.RawMessage(`"claude"`)}},
		"not text":  {Account: "grok:u1", Org: "grok", Extra: Extra{SeatProviderKey: json.RawMessage(`1`)}},
	} {
		if p := SeatProvider(s); p != "claude" {
			t.Errorf("%s: %q", name, p)
		}
	}
}

func TestProviderUsageValidate(t *testing.T) {
	ok := ProviderUsagePayload{Provider: "agy", Account: "default", Reading: &provider.Reading{Windows: []provider.Window{{Key: "k"}}}}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mut := range map[string]func(*ProviderUsagePayload){
		"claude":     func(p *ProviderUsagePayload) { p.Provider = "claude" },
		"bad id":     func(p *ProviderUsagePayload) { p.Provider = "Agy!" },
		"no account": func(p *ProviderUsagePayload) { p.Account = "" },
		"newline":    func(p *ProviderUsagePayload) { p.Label = "a\nb" },
		"window key": func(p *ProviderUsagePayload) { p.Reading = &provider.Reading{Windows: []provider.Window{{}}} },
		"label": func(p *ProviderUsagePayload) {
			p.Reading = &provider.Reading{Windows: []provider.Window{{Key: "grok.web.a", Label: strings.Repeat("x", 201)}}}
		},
		"raw": func(p *ProviderUsagePayload) {
			p.Reading = &provider.Reading{Raw: strings.Repeat("x", ProviderUsageMaxText+1)}
		},
		"models": func(p *ProviderUsagePayload) { p.Models = make([]provider.Model, ProviderUsageMaxModels+1) },
		"windows": func(p *ProviderUsagePayload) {
			p.Reading = &provider.Reading{Windows: make([]provider.Window, ProviderUsageMaxWindows+1)}
		},
	} {
		p := ok
		mut(&p)
		if p.Validate() == nil {
			t.Errorf("%s accepted", name)
		}
	}
	m := Meta{Machine: "m_1", Client: "wy/0.0.0-test", Now: time.Now()}
	if _, err := NewProviderUsage(m, ProviderSeat("grok", "u1"), ok); err == nil {
		t.Fatal("seat of another provider accepted")
	}
	r, err := NewProviderUsage(m, ProviderSeat("agy", "u1"), ok)
	if err != nil || r.Kind != KindProviderUsage || r.Slot != "" || r.Seat.Account != "agy:u1" {
		t.Fatalf("record: %+v %v", r, err)
	}
	if _, err := NewJobOutcome(m, json.RawMessage(`{`)); err == nil {
		t.Fatal("bad outcome JSON accepted")
	}
	if r, err := NewJobOutcome(m, json.RawMessage(`{"record_id":"job_x0000001"}`)); err != nil || r.Kind != KindJobOutcome || r.Seat != nil {
		t.Fatalf("job_outcome: %+v %v", r, err)
	}
}
