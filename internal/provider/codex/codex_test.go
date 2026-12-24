package codex

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mraj602/watchyard/internal/provider"
)

func TestGather(t *testing.T) {
	bin, err := filepath.Abs("../../codexcli/testdata/fake-codex")
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("FAKE_CODEX_LOG", log)
	second := t.TempDir()
	p := &Provider{Bin: bin, TTL: -1, Accts: []provider.AccountCfg{{Key: "two", Home: second}}}
	r := provider.Gather(context.Background(), p, true, provider.GatherOptions{Models: true, Usage: true})
	if !r.Installed || r.Install.Version != "codex-cli 0.180.0" || len(r.Errors) != 0 || len(r.Accounts) != 2 {
		t.Fatalf("%+v", r)
	}
	a := r.Accounts[0]
	if a.Key != "default" || !a.SignedIn || a.Email != "me@example.test" || a.Plan != "plus" || a.OpenURL != DefaultOpenURL ||
		r.Accounts[1].Label != "codex-two" {
		t.Fatalf("accounts %+v", r.Accounts)
	}
	ws := a.Reading.Windows
	if !a.Reading.Known || len(ws) != 2 || ws[0].Key != "codex.5h" || ws[0].Span != "5h" || *ws[0].UsedPct != 12 ||
		ws[0].ResetsAt == nil || ws[1].Key != "codex.weekly" || ws[1].Span != "weekly" {
		t.Fatalf("reading %+v", a.Reading)
	}
	if len(r.Models) != 2 || !r.Models[0].Default {
		t.Fatalf("models %+v", r.Models)
	}
	if p.OpenURL(a.Account, "some-thread") != "" {
		t.Fatal("a local thread has no link")
	}
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), "home:"+second) {
		t.Fatalf("the second account did not run with its CODEX_HOME: %s", b)
	}
}

func TestSignedOutAndAPIKey(t *testing.T) {
	bin, _ := filepath.Abs("../../codexcli/testdata/fake-codex")
	for login, want := range map[string]string{"none": "not signed in", "apikey": APIKeyNote} {
		t.Setenv("FAKE_CODEX_LOGIN", login)
		p := &Provider{Bin: bin, TTL: -1}
		r, err := p.Usage(context.Background(), provider.Account{Key: "default"})
		if err != nil || r.Known || r.Note != want || len(r.Windows) != 0 {
			t.Fatalf("%s: %+v %v", login, r, err)
		}
	}
}
