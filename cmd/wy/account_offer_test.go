package main

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/paths"
	"github.com/mraj602/watchyard/internal/provider"
)

func offerFixture(t *testing.T) *nextFixture {
	t.Helper()
	f := newNextFixture(t)
	f.seats = []map[string]any{
		seat("seat_1", "a1", "o1", "one@example.test", "claude-1", 30, 20),
		seat("seat_2", "a2", "o2", "two@example.test", "laptop-two", 10, 30),
	}
	f.set("next.strategy", "smart")
	return f
}

func fp(v float64) *float64 { return &v }

// offerStub gives the fixture a signed-in agy account (with room) and a grok account whose
// only window is Watchyard's own estimate.
func offerStub(t *testing.T, agyUsed float64) {
	t.Helper()
	reset := nextNow.Add(2 * time.Hour)
	prev := offerReports
	t.Cleanup(func() { offerReports = prev })
	offerReports = func(_ context.Context, _ config.Config, _ paths.Dirs, only string) []provider.Report {
		all := []provider.Report{
			{ID: "agy", Enabled: true, Installed: true,
				Accounts: []provider.AccountReport{{Account: provider.Account{Provider: "agy", Key: "agy-1", Label: "agy-1", SignedIn: true},
					Reading: &provider.Reading{Known: true, Windows: []provider.Window{
						{Key: "agy.gemini.5h", Group: "Gemini Models", Span: "5h", UsedPct: fp(agyUsed), ResetsAt: &reset},
						{Key: "agy.3p.5h", Group: "Claude and GPT models", Span: "5h", UsedPct: fp(0), ResetsAt: &reset}}}}},
				Models: []provider.Model{
					{ID: "gemini-4-hydrogen-high", QuotaGroup: "Gemini Models", Default: true},
					{ID: "gemini-3.8-flash-low", QuotaGroup: "Gemini Models"},
					{ID: "claude-sonnet-4-6", QuotaGroup: "Claude and GPT models"}}},
			{ID: "grok", Enabled: true, Installed: true,
				Accounts: []provider.AccountReport{{Account: provider.Account{Provider: "grok", Key: "grok-1", Label: "grok-1", SignedIn: true},
					Reading: &provider.Reading{Windows: []provider.Window{
						{Key: "grok.local.5h", Span: "5h", Estimate: true, SpendUSD: fp(2.4), Tokens: 99}}}},
					{Account: provider.Account{Provider: "grok", Key: "grok-2", Label: "grok-2", SignedIn: false}}},
				Models: []provider.Model{{ID: "grok-4.7"}, {ID: "grok-4.7-build-fast"}}},
		}
		var out []provider.Report
		for _, r := range all {
			if only == "" || string(r.ID) == only {
				out = append(out, r)
			}
		}
		return out
	}
}

func TestAccountNextAlternativesPlain(t *testing.T) {
	f := offerFixture(t)
	offerStub(t, 10)
	r := f.run("--no-reserve")
	if r.code != 0 {
		t.Fatalf("code %d %q", r.code, r.errOut)
	}
	for _, want := range []string{
		"Also available for simpler work (never picked automatically):",
		"Prefer these for tasks that are simple, short, well-bounded or don't need Claude. Pick a lighter model when the task is easy. Review the result.",
		"agy/agy-1  signed in  not chosen (treated as aggressive)",
		"limit Gemini Models 5h: 90% left, resets",
		"models, lightest first where known: gemini-3.8-flash-low, gemini-4-hydrogen-high (default), claude-sonnet-4-6",
		"run: wy agy run --account agy-1 --model <id> --task-kind <kind>",
		"grok/grok-1  signed in",
		"limits: limit information not available; try running it to see",
		"grok-4.7-build-fast, grok-4.7",
		"run: wy grok run --account grok-1 --model <id> --task-kind <kind>",
	} {
		if !strings.Contains(r.out, want) {
			t.Errorf("missing %q in:\n%s", want, r.out)
		}
	}
	if strings.Contains(r.out, "grok-2") || strings.Contains(r.out, "2.4") || strings.Contains(r.out, "spend") {
		t.Errorf("signed-out account or spend estimate shown:\n%s", r.out)
	}
	// the Claude pick is the first line, unchanged
	first, _, _ := strings.Cut(r.out, "\n")
	if strings.Contains(first, "agy") || strings.Contains(first, "grok") {
		t.Errorf("first line is not a Claude pick: %q", first)
	}
}

func TestAccountNextAlternativesProtectedMode(t *testing.T) {
	f := offerFixture(t)
	offerStub(t, 10)
	f.set("next.accounts.agy-1.mode", "protected")
	r := f.run("--no-reserve", "--explain")
	if !strings.Contains(r.out, "agy/agy-1  signed in  protected (set on this machine)") {
		t.Errorf("agy kind:\n%s", r.out)
	}
	if !strings.Contains(r.out, "Protected: ") {
		t.Errorf("no protected definition:\n%s", r.out)
	}
}

func TestAccountNextAlternativesNoRoom(t *testing.T) {
	f := offerFixture(t)
	offerStub(t, 100)
	r := f.run("--no-reserve")
	if !strings.Contains(r.out, "gemini-3.8-flash-low (no room)") || !strings.Contains(r.out, "claude-sonnet-4-6\n") {
		t.Errorf("per-group room:\n%s", r.out)
	}
}

func TestAccountNextAlternativesJSON(t *testing.T) {
	f := offerFixture(t)
	offerStub(t, 10)
	for _, args := range [][]string{{"--json", "--no-reserve"}, {"--json", "--no-reserve", "--task-kind", "bounded-fix"}} {
		r := f.run(args...)
		var d struct {
			Alternatives []struct {
				Provider, Account, Guidance string
				RunCommand                  string `json:"run_command"`
				Usable                      bool
				Windows                     []struct {
					RoomPct float64 `json:"room_pct"`
				}
				Models    []struct{ ID string }
				LimitNote string `json:"limit_note"`
			}
		}
		if err := json.Unmarshal([]byte(r.out), &d); err != nil || len(d.Alternatives) != 2 {
			t.Fatalf("%v %q", err, r.out)
		}
		a, g := d.Alternatives[0], d.Alternatives[1]
		if a.Provider != "agy" || !a.Usable || len(a.Windows) != 2 || a.Windows[0].RoomPct != 90 || len(a.Models) != 3 || a.Guidance == "" ||
			!strings.Contains(a.RunCommand, "wy agy run --account agy-1") {
			t.Errorf("agy %+v", a)
		}
		if g.Provider != "grok" || len(g.Windows) != 0 || g.LimitNote != "limit information not available; try running it to see" {
			t.Errorf("grok %+v", g)
		}
	}
}

func TestAccountNextAlternativesClaudeFull(t *testing.T) {
	f := offerFixture(t)
	offerStub(t, 10)
	f.seats = []map[string]any{
		seat("seat_1", "a1", "o1", "one@example.test", "claude-1", 100, 20),
		seat("seat_2", "a2", "o2", "two@example.test", "laptop-two", 20, 100),
	}
	r := f.run("--no-reserve")
	if r.code != 4 {
		t.Fatalf("code %d", r.code)
	}
	if !strings.Contains(r.out, "consider handing this to one of these") || !strings.Contains(r.out, "agy/agy-1") {
		t.Errorf("out:\n%s", r.out)
	}
}

func TestAccountNextProviderOffer(t *testing.T) {
	f := offerFixture(t)
	offerStub(t, 10)
	r := f.run("--provider", "agy")
	if r.code != 0 {
		t.Fatalf("code %d %q", r.code, r.errOut)
	}
	if strings.Contains(r.out, "grok/") || strings.Contains(r.out, "one@example") || !strings.Contains(r.out, "agy/agy-1") ||
		!strings.Contains(r.out, "never picked for you") || !strings.Contains(r.out, "next.may_launch") {
		t.Errorf("out:\n%s", r.out)
	}
	if len(f.leaseFiles()) != 0 {
		t.Errorf("--provider agy reserved a lease")
	}
}

func TestAccountNextProviderModes(t *testing.T) {
	f := offerFixture(t)
	offerStub(t, 10)
	f.set("next.may_launch", "true")
	f.set("next.accounts.agy-1.mode", "protected")
	r := f.run("--no-reserve", "--provider", "agy", "--task-kind", "bounded-fix")
	// plain: the header says "protected" and nothing else about the mode or caps
	if r.code != 0 || !strings.Contains(r.out, "protected (set on this machine)") {
		t.Fatalf("protected header: %d %q", r.code, r.out)
	}
	for _, no := range []string{"picked only when named", "cap Gemini", "cap Claude", "caps:", "preferred while it has room"} {
		if strings.Contains(r.out, no) {
			t.Errorf("plain output has %q:\n%s", no, r.out)
		}
	}
	if !strings.Contains(r.out, "limit Gemini Models 5h: 90% left") {
		t.Errorf("plain output lost the limit lines:\n%s", r.out)
	}
	r = f.run("--no-reserve", "--provider", "agy", "--task-kind", "bounded-fix", "--explain")
	if r.code != 0 || !strings.Contains(r.out, "protected: picked only when named") || !strings.Contains(r.out, "cap Gemini Models 5h: 60% (10% used)") {
		t.Fatalf("explain text: %d %q", r.code, r.out)
	}
	old := nextLaunchers["agy"]
	t.Cleanup(func() { nextLaunchers["agy"] = old })
	var got []string
	nextLaunchers["agy"] = func(args []string, _, _ io.Writer) error { got = args; return nil }
	r = f.run("--no-reserve", "--provider", "agy", "--task-kind", "bounded-fix", "--exec", "--", "go")
	if r.code != 0 || strings.Join(got, " ") != "--account agy-1 --task-kind bounded-fix go" {
		t.Fatalf("only protected account still launches: %d %q %v", r.code, r.errOut, got)
	}
	// --account without --exec shows that account only; an unknown one is refused.
	r = f.run("--no-reserve", "--provider", "agy", "--account", "agy-1", "--json")
	if r.code != 0 || !strings.Contains(r.out, `"account": "agy-1"`) {
		t.Fatalf("named: %d %q %q", r.code, r.out, r.errOut)
	}
	r = f.run("--no-reserve", "--provider", "agy", "--account", "agy-9", "--json")
	if r.code != 2 || !strings.Contains(r.errOut, `no signed-in agy account "agy-9"`) {
		t.Fatalf("unknown name ignored: %d %q %q", r.code, r.out, r.errOut)
	}
	f.set("next.accounts.agy-1.mode", "off")
	got = nil
	r = f.run("--no-reserve", "--provider", "agy", "--task-kind", "bounded-fix", "--exec", "--", "go")
	if r.code != 2 || got != nil {
		t.Fatalf("off account must not launch: %d %v %q", r.code, got, r.errOut)
	}
	r = f.run("--no-reserve", "--provider", "agy", "--task-kind", "bounded-fix", "--json")
	if !strings.Contains(r.out, `"mode": "off"`) {
		t.Errorf("json: %q", r.out)
	}
}
