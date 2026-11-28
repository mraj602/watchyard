package agy

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/agycli"
	"github.com/mraj602/watchyard/internal/provider"
)

// fakeAgy writes a fake agy; usage is the shell for /usage, rc the remote-control status text.
func fakeAgy(t *testing.T, usage, rc string) (bin, calls string) {
	t.Helper()
	dir := t.TempDir()
	td, _ := filepath.Abs("../../agycli/testdata")
	calls = filepath.Join(dir, "calls")
	if usage == "" {
		usage = "cat " + td + "/usage.json"
	}
	body := `#!/bin/sh
echo "$*" >> ` + calls + `
case "$*" in
"--version") echo "agy 1.4.2" ;;
"-p /usage --output-format json") ` + usage + ` ;;
"-p /model --output-format json") cat ` + td + `/model.json ;;
"-p /credits --output-format json") cat ` + td + `/credits.json ;;
"models") cat ` + td + `/models.txt ;;
"remote-control status") echo "` + rc + `" ;;
*) exit 9 ;;
esac
`
	bin = filepath.Join(dir, "agy")
	if err := os.WriteFile(bin, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, calls
}

func newP(t *testing.T, bin string) *Provider {
	home := t.TempDir()
	d := agycli.LogDir(home)
	os.MkdirAll(d, 0o700)
	os.WriteFile(filepath.Join(d, "cli-20261128_101500.log"), []byte("applyAuthResult: email=me@example.test, authMethod=consumer\n"), 0o600)
	return &Provider{Home: home, Bin: bin, RemoteControl: true, Now: func() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) }}
}

func TestWindowKey(t *testing.T) {
	for in, want := range map[string]string{"gemini-5h": "agy.gemini.5h", "gemini-weekly": "agy.gemini.weekly",
		"3p-weekly": "agy.3p.weekly", "3p-5h": "agy.3p.5h", "odd": "agy.odd"} {
		if got := WindowKey(in); got != want {
			t.Errorf("WindowKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestProviderFromFake(t *testing.T) {
	bin, calls := fakeAgy(t, "", "Remote control instance: not assigned yet")
	p := newP(t, bin)
	ctx := context.Background()
	in, ok := p.Detect(ctx)
	if !ok || in.Bin != bin || in.Version != "agy 1.4.2" {
		t.Fatal(in, ok)
	}
	as, _ := p.Accounts(ctx)
	if len(as) != 1 || as[0].Key != "default" || as[0].Label != "agy" || as[0].Email != "me@example.test" || !as[0].SignedIn || as[0].AuthNote != "" {
		t.Fatalf("accounts %+v", as)
	}
	r, err := p.Usage(ctx, as[0])
	if err != nil || !r.Known || r.Source != provider.SourceCLIUsage || len(r.Windows) != 4 || r.Credits == nil || *r.Credits != 0 {
		t.Fatalf("reading %+v %v", r, err)
	}
	w := r.Windows[1]
	if w.Key != "agy.gemini.5h" || w.Group != "Gemini Models" || w.Span != "5h" || *w.UsedPct != 0.108 ||
		!w.ResetsAt.Equal(time.Date(2026, 11, 28, 23, 0, 0, 0, time.UTC)) {
		t.Fatalf("window %+v", w)
	}
	if r.Windows[2].Key != "agy.3p.weekly" || r.Windows[2].Group != "Claude and GPT models" || *r.Windows[2].UsedPct != 0 {
		t.Fatalf("3p %+v", r.Windows[2])
	}
	ms, err := p.Models(ctx, as[0])
	if err != nil || len(ms) != 4 || !ms[0].Default || ms[1].Default || ms[0].QuotaGroup != "Gemini Models" || ms[2].QuotaGroup != "Claude and GPT models" {
		t.Fatalf("models %+v %v", ms, err)
	}
	p.Default = "claude-sonnet-4-6"
	ms, _ = p.Models(ctx, as[0])
	if ms[0].Default || !ms[2].Default {
		t.Fatalf("configured default %+v", ms)
	}
	if u := p.OpenURL(as[0], ""); u != DefaultOpenURL {
		t.Fatal(u)
	}
	if u := p.OpenURL(as[0], "conv-1"); u != "" {
		t.Fatalf("no instance yet: %q", u)
	}
	if _, err := p.JobUsage(ctx, as[0], "x"); err != provider.ErrUnsupported {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(calls)
	if strings.Contains(string(b), "start") || strings.Contains(string(b), "--remote-control") {
		t.Fatalf("daemon touched:\n%s", b)
	}
}

func TestSessionLinks(t *testing.T) {
	if got := SessionURL("https://antigravity.google.com/", "worker-7f3a", "c-123"); got != "https://antigravity.google.com/r/worker-7f3a?p=c%2Fc-123" {
		t.Fatal(got)
	}
	if SessionURL("https://x.test", "", "c") != "" || SessionURL("https://x.test", "i", "") != "" {
		t.Fatal("link without instance or conversation")
	}
	bin, calls := fakeAgy(t, "", "Instance: worker-7f3a")
	p := newP(t, bin)
	a := provider.Account{Key: "default"}
	if got := p.OpenURL(a, "c-123"); got != "https://antigravity.google.com/r/worker-7f3a?p=c%2Fc-123" {
		t.Fatal(got)
	}
	p.OpenBase = "https://agy.example.test"
	if got := p.OpenURL(a, ""); got != "https://agy.example.test/r/worker-7f3a" {
		t.Fatal(got) // the account link is the RC page, so the board's Open reaches it
	}
	p.RemoteControl = false
	if got := p.OpenURL(a, ""); got != "https://agy.example.test" {
		t.Fatal(got)
	}
	os.Remove(calls)
	if got := p.OpenURL(a, "c-123"); got != "" {
		t.Fatalf("remote_control off: %q", got)
	}
	if _, err := os.Stat(calls); err == nil {
		t.Fatal("remote_control off still ran agy")
	}
}

func TestAPIKeyLogin(t *testing.T) {
	bin, _ := fakeAgy(t, "exit 2", "")
	p := newP(t, bin)
	ctx := context.Background()
	as, _ := p.Accounts(ctx)
	if !as[0].SignedIn || as[0].AuthNote != "api-key, no plan quota" {
		t.Fatalf("%+v", as)
	}
	r, _ := p.Usage(ctx, as[0])
	if r.Known || r.Note != APIKeyNote || len(r.Windows) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestNotInstalled(t *testing.T) {
	p := &Provider{Home: t.TempDir(), Locate: func(string) (string, error) { return "", agycli.ErrNotFound }}
	if _, ok := p.Detect(context.Background()); ok {
		t.Fatal("detected")
	}
	if as, err := p.Accounts(context.Background()); as != nil || err != nil {
		t.Fatal(as, err)
	}
	p = &Provider{Bin: filepath.Join(t.TempDir(), "missing")}
	if _, ok := p.Detect(context.Background()); ok {
		t.Fatal("configured missing bin detected")
	}
}
