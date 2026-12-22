package provider

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

type fake struct {
	id        ID
	installed bool
	accounts  []Account
	acctErr   error
	usageErr  error
	models    []Model
	modelErr  error
	sessions  []Session
	calls     []string
}

func (f *fake) ID() ID { return f.id }
func (f *fake) Detect(context.Context) (Install, bool) {
	f.calls = append(f.calls, "detect")
	return Install{Bin: "/bin/" + string(f.id), Version: "1.0"}, f.installed
}
func (f *fake) Accounts(context.Context) ([]Account, error) {
	f.calls = append(f.calls, "accounts")
	return f.accounts, f.acctErr
}
func (f *fake) Usage(_ context.Context, a Account) (Reading, error) {
	f.calls = append(f.calls, "usage "+a.Key)
	at := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	return Reading{Known: true, Source: SourceCLIUsage, At: at, Windows: []Window{{Key: "k.5h", Span: "5h", UsedPct: Pct(12.5)}}}, f.usageErr
}
func (f *fake) Models(context.Context, Account) ([]Model, error) {
	f.calls = append(f.calls, "models")
	return f.models, f.modelErr
}
func (f *fake) OpenURL(a Account, s string) string { return "https://example.test/" + a.Key }
func (f *fake) JobUsage(context.Context, Account, string) (JobUsage, error) {
	return JobUsage{}, ErrUnsupported
}

type lister struct{ *fake }

func (l lister) Sessions(context.Context, Account) ([]Session, error) { return l.sessions, nil }

func TestRegistryOrderAndReplace(t *testing.T) {
	var r Registry
	a, b := &fake{id: Grok}, &fake{id: Agy}
	r.Register(a)
	r.Register(b)
	a2 := &fake{id: Grok}
	r.Register(a2)
	all := r.All()
	if len(all) != 2 || all[0] != Provider(a2) || all[1] != Provider(b) {
		t.Fatalf("all %v", all)
	}
	if p, ok := r.Get(Agy); !ok || p != Provider(b) {
		t.Fatal("get")
	}
	if _, ok := r.Get(Claude); ok {
		t.Fatal("get missing")
	}
	r.Reset()
	if len(r.All()) != 0 {
		t.Fatal("reset")
	}
	Reset()
	Register(a)
	if len(All()) != 1 {
		t.Fatal("process registry")
	}
	if _, ok := Get(Grok); !ok {
		t.Fatal("process get")
	}
	Reset()
}

func TestValid(t *testing.T) {
	if !Valid("agy") || Valid("gemini") {
		t.Fatal("Valid")
	}
}

func TestGatherDisabledAndMissing(t *testing.T) {
	f := &fake{id: Agy, installed: true}
	rep := Gather(context.Background(), f, false, GatherOptions{Usage: true})
	if rep.Enabled || rep.Installed || len(f.calls) != 0 {
		t.Fatalf("disabled ran %v: %+v", f.calls, rep)
	}
	b, _ := json.Marshal(rep)
	if string(b) != `{"id":"agy","enabled":false,"installed":false,"accounts":[],"models":[]}` {
		t.Fatalf("json %s", b)
	}
	f = &fake{id: Agy}
	rep = Gather(context.Background(), f, true, GatherOptions{Usage: true})
	if !rep.Enabled || rep.Installed || rep.Install != nil || strings.Join(f.calls, ",") != "detect" {
		t.Fatalf("missing %v %+v", f.calls, rep)
	}
}

func TestGatherFull(t *testing.T) {
	f := &fake{id: Grok, installed: true,
		accounts: []Account{{Provider: Grok, Key: "default", Label: "grok", SignedIn: true}},
		models:   []Model{{ID: "m1", Default: true}}, sessions: []Session{{ID: "s1", Turns: 2, TotalTokens: 9}}}
	rep := Gather(context.Background(), lister{f}, true, GatherOptions{Models: true, Usage: true, Sessions: true})
	if !rep.Installed || rep.Install.Bin != "/bin/grok" || len(rep.Accounts) != 1 || len(rep.Models) != 1 || len(rep.Errors) != 0 {
		t.Fatalf("%+v", rep)
	}
	a := rep.Accounts[0]
	if a.OpenURL != "https://example.test/default" || a.Reading == nil || !a.Reading.Known || len(a.Sessions) != 1 {
		t.Fatalf("account %+v", a)
	}
	// Without the options nothing slow runs.
	f.calls = nil
	rep = Gather(context.Background(), lister{f}, true, GatherOptions{})
	if strings.Join(f.calls, ",") != "detect,accounts" || rep.Accounts[0].Reading != nil || rep.Accounts[0].Sessions != nil {
		t.Fatalf("calls %v %+v", f.calls, rep)
	}
}

func TestGatherCollectsErrors(t *testing.T) {
	f := &fake{id: Agy, installed: true, accounts: []Account{{Key: "default"}},
		acctErr: errors.New("boom"), usageErr: errors.New("slow"), modelErr: errors.New("nope")}
	rep := Gather(context.Background(), f, true, GatherOptions{Models: true, Usage: true})
	want := "accounts: boom|usage default: slow|models: nope"
	if strings.Join(rep.Errors, "|") != want {
		t.Fatalf("errors %q", rep.Errors)
	}
	f.modelErr = ErrUnsupported
	f.acctErr, f.usageErr = nil, nil
	if rep = Gather(context.Background(), f, true, GatherOptions{Models: true}); len(rep.Errors) != 0 {
		t.Fatalf("unsupported is not an error: %v", rep.Errors)
	}
}

func TestSummary(t *testing.T) {
	reset := time.Date(2026, 11, 28, 23, 0, 0, 0, time.Local)
	spend := 0.25
	cr := 3.0
	for _, c := range []struct {
		r    *Reading
		want string
	}{
		{nil, "usage not read"},
		{&Reading{}, "no usage reading"},
		{&Reading{Note: "api-key, no plan quota"}, "api-key, no plan quota"},
		{&Reading{Known: true, Windows: []Window{{Key: "agy.gemini.5h", UsedPct: Pct(0.108), ResetsAt: &reset}}, Credits: &cr},
			"agy.gemini.5h 0% resets Nov 28 23:00, credits 3"},
		{&Reading{Note: "not here", Windows: []Window{{Key: "grok.local.5h", Estimate: true, SpendUSD: &spend}}},
			"grok.local.5h ~$0.25 (estimate), not here"},
	} {
		if got := Summary(c.r); got != c.want {
			t.Errorf("Summary = %q, want %q", got, c.want)
		}
	}
}

func TestSummaryLabelledWindow(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	reset := now.Add(80 * time.Minute)
	past := now.Add(-time.Minute)
	rem, tot := int64(3), int64(10)
	cases := []struct {
		name string
		w    Window
		want string
	}{
		{"pct and reset", Window{Key: "grok.web.a", Label: "grok.com limits · Grok 4 (2h)", UsedPct: Pct(12), ResetsAt: &reset}, "grok.com limits · Grok 4 (2h): 12% used, resets in 1h20m"},
		{"counts only", Window{Key: "grok.web.a", Label: "Imagine", Remaining: &rem, Total: &tot}, "Imagine: 3 of 10 left"},
		{"past reset", Window{Key: "grok.web.a", Label: "L", UsedPct: Pct(100), ResetsAt: &past}, "L: 100% used, reset"},
		{"nothing", Window{Key: "grok.web.a", Label: "L"}, "L: no reading"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Summary(&Reading{At: now, Known: true, Windows: []Window{c.w}}); got != c.want {
				t.Fatalf("%q want %q", got, c.want)
			}
		})
	}
	for d, want := range map[time.Duration]string{30 * time.Second: "30s", 12 * time.Minute: "12m", 2 * time.Hour: "2h", 50 * time.Hour: "2d2h"} {
		if got := FormatSpan(d); got != want {
			t.Errorf("FormatSpan(%v)=%q want %q", d, got, want)
		}
	}
}
