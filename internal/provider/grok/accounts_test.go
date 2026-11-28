package grok

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mraj602/watchyard/internal/provider"
)

func TestAccountEnvAndDir(t *testing.T) {
	if env := AccountEnv([]string{"A=1"}, provider.AccountCfg{Key: "default"}); len(env) != 1 || env[0] != "A=1" {
		t.Fatalf("default must leave the base alone, got %v", env)
	}
	env := AccountEnv([]string{"A=1", "GROK_HOME=/old"}, provider.AccountCfg{Key: "two", Home: "/g/two"})
	if strings.Join(env, " ") != "A=1 GROK_HOME=/g/two" {
		t.Fatalf("env = %v", env)
	}
	if got := GrokDir("/u", provider.AccountCfg{Key: "default"}); got != filepath.Join("/u", ".grok") {
		t.Fatal(got)
	}
	if got := GrokDir("/u", provider.AccountCfg{Key: "two", Home: "/g/two"}); got != "/g/two" {
		t.Fatal(got)
	}
}

func TestAccountsPerHome(t *testing.T) {
	home := t.TempDir()
	two := filepath.Join(t.TempDir(), "grok-two")
	if err := os.MkdirAll(two, 0o700); err != nil {
		t.Fatal(err)
	}
	p := &Provider{Home: home, Bin: fakeGrok(t, `echo '{}'`),
		Accts: []provider.AccountCfg{{Key: "default"}, {Key: "two", Home: two}}}
	as, err := p.Accounts(context.Background())
	if err != nil || len(as) != 2 {
		t.Fatalf("accounts = %+v, %v", as, err)
	}
	if as[0].Key != "default" || as[1].Key != "two" || as[1].Label != "grok-two" {
		t.Fatalf("accounts = %+v", as)
	}
	if len(as[1].Env) == 0 || as[1].Env[len(as[1].Env)-1] != "GROK_HOME="+two {
		t.Fatalf("env = %v", as[1].Env)
	}
	if as[1].SignedIn {
		t.Fatal("an empty account home is not signed in")
	}
}

func TestNamedNativeAccountIsNotListedTwice(t *testing.T) {
	p := &Provider{Home: t.TempDir(), Bin: fakeGrok(t, `echo '{}'`),
		Accts: []provider.AccountCfg{{Key: "grok-1"}}}
	as, err := p.Accounts(context.Background())
	if err != nil || len(as) != 1 || as[0].Key != "grok-1" || as[0].Label != "grok-1" || len(as[0].Env) != 0 {
		t.Fatalf("accounts = %+v, %v", as, err)
	}
	if got := GrokDir("/u", provider.AccountCfg{Key: "grok-1"}); got != filepath.Join("/u", ".grok") {
		t.Fatal(got)
	}
}
