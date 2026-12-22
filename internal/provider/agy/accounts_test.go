package agy

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mraj602/watchyard/internal/agycli"
	"github.com/mraj602/watchyard/internal/provider"
)

func TestAccountEnvAndDataHome(t *testing.T) {
	if env := AccountEnv([]string{"A=1"}, provider.AccountCfg{Key: "default"}); len(env) != 1 || env[0] != "A=1" {
		t.Fatalf("default account must leave the base alone, got %v", env)
	}
	env := AccountEnv([]string{"A=1", "HOME=/old"}, provider.AccountCfg{Key: "work", Home: "/h/work"})
	if strings.Join(env, " ") != "A=1 HOME=/h/work" {
		t.Fatalf("env = %v", env)
	}
	if got := DataHome("/u", provider.AccountCfg{Key: "default"}); got != "/u" {
		t.Fatal(got)
	}
	if got := DataHome("/u", provider.AccountCfg{Key: "work", Home: "/h/work"}); got != "/h/work" {
		t.Fatal(got)
	}
}

// A configured account runs agy with its own HOME; the default account's cache is separate.
func TestAccountsRunWithOwnHome(t *testing.T) {
	dir := t.TempDir()
	td, _ := filepath.Abs("../../agycli/testdata")
	seen := filepath.Join(dir, "seen")
	body := `#!/bin/sh
echo "$HOME $*" >> ` + seen + `
case "$*" in
"--version") echo "agy 1.4.2" ;;
"-p /usage --output-format json") cat ` + td + `/usage.json ;;
"remote-control status") echo "Instance: box-$(basename $HOME)" ;;
*) exit 9 ;;
esac
`
	bin := filepath.Join(dir, "agy")
	if err := os.WriteFile(bin, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	p := newP(t, bin)
	work := t.TempDir()
	p.Accts = []provider.AccountCfg{{Key: "default"}, {Key: "work", Home: work, Label: "Work"}}
	ctx := context.Background()
	as, err := p.Accounts(ctx)
	if err != nil || len(as) != 2 || as[0].Key != "default" || as[1].Key != "work" {
		t.Fatalf("accounts = %+v, %v", as, err)
	}
	if as[1].Label != "Work" || len(as[1].Env) == 0 || as[1].Env[len(as[1].Env)-1] != "HOME="+work {
		t.Fatalf("work account = %+v", as[1])
	}
	if _, err := p.Usage(ctx, as[1]); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(seen)
	if !strings.Contains(string(b), work+" -p /usage") {
		t.Fatalf("usage did not run under the account HOME:\n%s", b)
	}
	// The same arguments for another account are not served from the first one's cache.
	if _, err := p.Usage(ctx, as[0]); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(seen)
	if strings.Count(string(b), "-p /usage") != 2 {
		t.Fatalf("accounts share a usage cache:\n%s", b)
	}
	want := "https://antigravity.google.com/r/box-" + filepath.Base(work)
	if got := p.OpenURL(as[1], ""); got != want {
		t.Fatalf("RC link = %q, want %q", got, want)
	}
	_ = agycli.Timeout
}
