package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProviderDefaults(t *testing.T) {
	c := Defaults()
	for _, id := range ProviderIDs {
		r := c.Provider(id)
		if !r.Enabled || !r.RemoteControl || r.Bin != "" || r.OpenURL == "" || r.Accounts == nil {
			t.Errorf("%s defaults %+v", id, r)
		}
	}
	if c.Provider("agy").UsagePoll != 5*time.Minute || c.Provider("grok").UsagePoll != 0 {
		t.Fatal("usage_poll defaults")
	}
	if c.Provider("agy").OpenURL != "https://antigravity.google.com" {
		t.Fatal(c.Provider("agy").OpenURL)
	}
}

func TestProviderKeysRoundTrip(t *testing.T) {
	dir := t.TempDir()
	f, _ := Load(dir)
	for _, kv := range [][]string{
		{"providers.agy.enabled", "false"},
		{"providers.agy.bin", "/opt/agy/bin/agy"},
		{"providers.agy.default_model", "gemini-4-hydrogen-high"},
		{"providers.agy.usage_poll", "0"},
		{"providers.agy.remote_control", "false"},
		{"providers.grok.open_url", "https://grok.example.test"},
		{"providers.grok.usage_poll", "90s"},
		{"providers.grok.accounts.default.label", "xai"},
		{"providers.claude.accounts.~/.claude-2.colour", "#112233"},
	} {
		if err := f.Set(kv[0], kv[1:]); err != nil {
			t.Fatalf("set %v: %v", kv, err)
		}
	}
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	f, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := f.Get("providers.agy.bin"); err != nil || v != "/opt/agy/bin/agy" {
		t.Fatal(v, err)
	}
	if v, err := f.Get("providers.claude.accounts.~/.claude-2.colour"); err != nil || v != "#112233" {
		t.Fatal(v, err)
	}
	c, err := f.Typed()
	if err != nil {
		t.Fatal(err)
	}
	a := c.Provider("agy")
	if a.Enabled || a.RemoteControl || a.Bin != "/opt/agy/bin/agy" || a.DefaultModel != "gemini-4-hydrogen-high" || a.UsagePoll != 0 {
		t.Fatalf("agy %+v", a)
	}
	g := c.Provider("grok")
	if !g.Enabled || g.OpenURL != "https://grok.example.test" || g.UsagePoll != 90*time.Second || g.Accounts["default"].Label != "xai" {
		t.Fatalf("grok %+v", g)
	}
	if c.Provider("claude").Accounts["~/.claude-2"].Colour != "#112233" {
		t.Fatal("claude account colour")
	}
	if u := f.Unknown(); len(u) != 0 {
		t.Fatalf("unknown %v", u)
	}
	if err := f.Delete("providers.agy.bin"); err != nil {
		t.Fatal(err)
	}
	c, _ = f.Typed()
	if c.Provider("agy").Bin != "" {
		t.Fatal("delete")
	}
}

func TestProviderKeysRefuseBadValues(t *testing.T) {
	f, _ := Load(t.TempDir())
	for _, kv := range [][]string{
		{"providers.gemini.enabled", "true"},
		{"providers.agy.bogus", "1"},
		{"providers.agy.enabled", "maybe"},
		{"providers.agy.open_url", "http://antigravity.google.com"},
		{"providers.agy.open_url", "https://user@x.test"},
		{"providers.agy.usage_poll", "soon"},
		{"providers.agy.usage_poll", "-5m"},
		{"providers.agy.default_model", "two words"},
		{"providers.agy.bin", " "},
		{"providers.agy.accounts.default.label", "Bad Label"},
		{"providers.agy.accounts.default.colour", "red"},
		{"providers.agy.accounts.default.mode", "x"},
		{"providers.agy.enabled", "true", "false"},
	} {
		if err := f.Set(kv[0], kv[1:]); err == nil {
			t.Errorf("set %v accepted", kv)
		}
	}
}

func TestProviderHandEditedFile(t *testing.T) {
	dir := t.TempDir()
	body := "[providers.agy]\nenabled = false\nusage_poll = \"10m\"\nshiny = 1\n[providers.agy.accounts.default]\nlabel = \"gem\"\nweight = 2\n[providers.gemini]\nenabled = true\n"
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	c, err := f.Typed()
	if err != nil {
		t.Fatal(err)
	}
	if a := c.Provider("agy"); a.Enabled || a.UsagePoll != 10*time.Minute || a.Accounts["default"].Label != "gem" {
		t.Fatalf("agy %+v", a)
	}
	got := map[string]bool{}
	for _, k := range f.Unknown() {
		got[k] = true
	}
	for _, k := range []string{"providers.agy.shiny", "providers.agy.accounts.default.weight", "providers.gemini"} {
		if !got[k] {
			t.Errorf("unknown misses %s (got %v)", k, f.Unknown())
		}
	}
}
