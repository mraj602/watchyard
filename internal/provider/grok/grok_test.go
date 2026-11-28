package grok

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/grokpeer"
	"github.com/mraj602/watchyard/internal/provider"
)

func fakeGrok(t *testing.T, usageJSON string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "grok")
	body := `#!/bin/sh
case "$*" in
"--version") echo "grok 4.7.1" ;;
"usage --json") ` + usageJSON + ` ;;
"usage a1") echo '{"sessionId":"a1","session":{"inputTokens":3,"outputTokens":2,"totalTokens":5,"modelCalls":1,"costUsdTicks":100000000,"turnCount":1,"primaryModelId":"m"}}' ;;
"models") printf 'Models:\n  * grok-4.7 (default)\n  - grok-4.6\n' ;;
*) exit 1 ;;
esac
`
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParseModelsCache(t *testing.T) {
	b, err := os.ReadFile("testdata/models_cache.json")
	if err != nil {
		t.Fatal(err)
	}
	var c cache
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	ms, err := ParseModelsCache(c.Models)
	if err != nil {
		t.Fatal(err)
	}
	want := []provider.Model{
		{ID: "grok-4.7", Name: "Grok 4.7", ContextTokens: []int{256000}, Efforts: []string{"low", "high"}},
		{ID: "grok-4.6", Name: "Grok 4.6", ContextTokens: []int{128000, 256000}},
		{ID: "grok-code-1", Name: "Grok Code", Hidden: true},
	}
	if !reflect.DeepEqual(ms, want) {
		t.Fatalf("models\n%+v\nwant\n%+v", ms, want)
	}
	if _, err := ParseModelsCache(json.RawMessage(`[]`)); err == nil {
		t.Fatal("array accepted")
	}
}

func TestParseModelsText(t *testing.T) {
	ms := ParseModelsText("Models:\n  * grok-4.7 (default)\n  - grok-4.6\n\n")
	if len(ms) != 2 || ms[0].ID != "grok-4.7" || !ms[0].Default || ms[1].ID != "grok-4.6" || ms[1].Default {
		t.Fatalf("%+v", ms)
	}
}

func TestProviderShellRoute(t *testing.T) {
	home, state := t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(home, ".grok"), 0o700)
	b, _ := os.ReadFile("testdata/models_cache.json")
	os.WriteFile(filepath.Join(home, ".grok", "models_cache.json"), b, 0o600)
	os.WriteFile(filepath.Join(home, ".grok", "experiments_remote.json"), []byte(`{"user_id":"u-42"}`), 0o600)
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	h := &grokpeer.Host{State: state}
	if err := h.Save(grokpeer.Record{ID: "a1", Name: "pal", Dir: "/w", LastRun: now.Add(-time.Hour), Turns: 1, Tokens: 5}); err != nil {
		t.Fatal(err)
	}
	if err := h.Save(grokpeer.Record{ID: "old", Dir: "/w", LastRun: now.Add(-6 * time.Hour), Turns: 4, Tokens: 40}); err != nil {
		t.Fatal(err)
	}
	p := &Provider{Home: home, Bin: fakeGrok(t, `echo "Error: grok usage can't show your plan's usage here yet. Run /usage inside grok instead." >&2; exit 1`),
		State: state, Default: "grok-4.6", Now: func() time.Time { return now }}
	ctx := context.Background()
	in, ok := p.Detect(ctx)
	if !ok || in.Version != "grok 4.7.1" {
		t.Fatal(in, ok)
	}
	as, _ := p.Accounts(ctx)
	if len(as) != 1 || as[0].Key != "default" || as[0].UserID != "u-42" || !as[0].SignedIn || as[0].AuthNote != "auth oauth" || as[0].Email != "" {
		t.Fatalf("accounts %+v", as)
	}
	r, err := p.Usage(ctx, as[0])
	if err != nil || r.Known || r.Source != provider.SourceLocalSession || !strings.Contains(r.Note, "can't show your plan's usage here yet") {
		t.Fatalf("reading %+v %v", r, err)
	}
	if len(r.Windows) != 2 || r.Windows[0].Key != "grok.local.5h" || !r.Windows[0].Estimate || r.Windows[0].Tokens != 5 ||
		*r.Windows[0].SpendUSD != 0.01 || r.Windows[1].Key != "grok.local.7d" || r.Windows[1].Tokens != 45 || r.Windows[0].UsedPct != nil {
		t.Fatalf("windows %+v", r.Windows)
	}
	if got := p.AccountLine(r); got != UnavailableLine {
		t.Fatal(got)
	}
	ss, _ := p.Sessions(ctx, as[0])
	if len(ss) != 2 {
		t.Fatalf("sessions %+v", ss)
	}
	byID := map[string]provider.Session{ss[0].ID: ss[0], ss[1].ID: ss[1]}
	if got := Line(byID["a1"]); got != "1 turns, 1 model calls, 5 tokens (3 in, 2 out, 0 cached), about $0.010, m" {
		t.Fatal(got)
	}
	if got := Line(byID["old"]); got != "4 turns, 40 tokens (watchyard runs)" {
		t.Fatal(got)
	}
	ms, _ := p.Models(ctx, as[0])
	if len(ms) != 3 || ms[0].Default || !ms[1].Default {
		t.Fatalf("models %+v", ms)
	}
	if p.OpenURL(as[0], "") != DefaultOpenURL || p.OpenURL(as[0], "a1") != "" {
		t.Fatal("open url")
	}
	ju, err := p.JobUsage(ctx, as[0], "a1")
	if err != nil || ju.InputTokens != 3 || ju.CostUSD == nil {
		t.Fatalf("job %+v %v", ju, err)
	}
}

func TestPlanPrinted(t *testing.T) {
	p := &Provider{Home: t.TempDir(), Bin: fakeGrok(t, `echo '{"plan": "SuperGrok", "used": 12}'`), State: t.TempDir()}
	r, _ := p.Usage(context.Background(), provider.Account{Key: "default"})
	if r.Source != provider.SourceCLIUsage || r.Raw != `{"plan":"SuperGrok","used":12}` {
		t.Fatalf("%+v", r)
	}
	if got := p.AccountLine(r); got != `plan {"plan":"SuperGrok","used":12}` {
		t.Fatal(got)
	}
	ms, _ := p.Models(context.Background(), provider.Account{})
	if len(ms) != 2 || !ms[0].Default {
		t.Fatalf("models from grok models %+v", ms)
	}
	as, _ := p.Accounts(context.Background())
	if as[0].SignedIn || as[0].UserID != "" {
		t.Fatalf("no cache, no sign-in: %+v", as)
	}
}
