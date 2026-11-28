package capability

import (
	"strings"
	"testing"

	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/scan"
)

// The model ids the provider CLIs list; defaults.toml must have a table for each.
var listed = []string{
	"grok/grok-4.7", "grok/grok-4.7-build-fast", "grok/grok-4.6", "grok/grok-4.5",
	"agy/gemini-4-hydrogen-low", "agy/gemini-4-hydrogen-medium", "agy/gemini-4-hydrogen-high", "agy/gemini-4-hydrogen-xhigh",
	"agy/gemini-3.8-flash-low", "agy/gemini-3.8-flash-medium", "agy/gemini-3.8-flash-high",
	"agy/claude-sonnet-4-6", "agy/claude-opus-4-6-thinking", "agy/gpt-oss-120b-medium",
	"claude/opus", "claude/sonnet", "claude/haiku",
}

// TestDefaultsLint is the facts-only rule for defaults.toml.
func TestDefaultsLint(t *testing.T) {
	raw, err := Raw()
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{}
	for _, k := range AllowedKeys {
		allowed[k] = true
	}
	for _, k := range listed {
		if _, ok := raw[k]; !ok {
			t.Errorf("defaults.toml has no table for %s", k)
		}
	}
	for key, tbl := range raw {
		p, m, ok := strings.Cut(key, "/")
		if !ok || p == "" || m == "" || (p != "claude" && p != "grok" && p != "agy") {
			t.Errorf("%s: table name is not <claude|grok|agy>/<model>", key)
		}
		for k, v := range tbl {
			if !allowed[k] {
				t.Errorf("%s: key %q is not allowed (facts only: %s)", key, k, strings.Join(AllowedKeys, ", "))
			}
			lk := strings.ToLower(k)
			if strings.Contains(lk, "strength") || strings.Contains(lk, "weak") || strings.Contains(lk, "good") || strings.Contains(lk, "best") {
				t.Errorf("%s: free-text judgement field %q", key, k)
			}
			_ = v
		}
		if q, _ := tbl["quality"].(string); q != Unknown {
			t.Errorf("%s: quality = %v, want %q (quality is measured, never written)", key, tbl["quality"], Unknown)
		}
		src, _ := tbl["source"].(string)
		for _, pk := range PriceKeys {
			v, present := tbl[pk]
			if !present {
				t.Errorf("%s: %s missing (write %q when not known)", key, pk, Unknown)
				continue
			}
			if !IsUnknown(v) && strings.TrimSpace(src) == "" {
				t.Errorf("%s: %s = %v has no source", key, pk, v)
			}
		}
	}
	if _, err := Defaults(); err != nil {
		t.Fatal(err)
	}
}

// TestClaudePricesMatchScan keeps the copied Claude prices equal to the yardstick they cite.
func TestClaudePricesMatchScan(t *testing.T) {
	fs, err := Defaults()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fs {
		if f.Provider != "claude" || f.PriceInput == nil {
			continue
		}
		r, ok := scan.RateFor(f.Model)
		if !ok {
			t.Errorf("%s has a price but scan has no rate for it", f.Key())
			continue
		}
		if *f.PriceInput != r.Input || *f.PriceOutput != r.Output || *f.PriceCacheRead != r.Read {
			t.Errorf("%s: %v/%v/%v, scan says %v/%v/%v", f.Key(), *f.PriceInput, *f.PriceOutput, *f.PriceCacheRead, r.Input, r.Output, r.Read)
		}
	}
}

func f64(v float64) *float64 { return &v }
func bptr(v bool) *bool      { return &v }

func TestMergeOverrides(t *testing.T) {
	c := config.Defaults()
	c.Capability = map[string]config.CapabilityOverride{
		"grok/grok-4.7":           {PriceInput: f64(3), PriceOutput: f64(15), Source: "xAI price page 2026-11"},
		"agy/gpt-oss-120b-medium": {Disabled: bptr(true)},
		"grok/grok-9":             {PriceInput: f64(1)},
	}
	fs, err := Facts(c)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Fact{}
	for _, f := range fs {
		by[f.Key()] = f
	}
	g := by["grok/grok-4.7"]
	if g.From != FromConfig || g.PriceInput == nil || *g.PriceInput != 3 || *g.PriceOutput != 15 || g.Source != "xAI price page 2026-11" {
		t.Fatalf("grok-4.7 override not applied: %+v", g)
	}
	if g.PriceCacheRead != nil {
		t.Fatalf("cache price must stay unknown")
	}
	if len(g.Efforts) != 4 || g.Quality != Unknown {
		t.Fatalf("override must keep the default facts and quality unknown: %+v", g)
	}
	if a := by["agy/gpt-oss-120b-medium"]; !a.Disabled || a.From != FromConfig || a.PriceInput != nil {
		t.Fatalf("disabled override: %+v", a)
	}
	n := by["grok/grok-9"]
	if n.From != FromConfig || n.Source != "config.toml" || n.Quality != Unknown || *n.PriceInput != 1 {
		t.Fatalf("new model override: %+v", n)
	}
	if d := by["grok/grok-4.6"]; d.From != FromDefaults || d.PriceInput != nil {
		t.Fatalf("untouched model changed: %+v", d)
	}
}

// TestConfigOverridePrecedence goes through `wy config set`'s path: the stored override
// beats the default, and deleting it restores the default.
func TestConfigOverridePrecedence(t *testing.T) {
	f, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Set("capability.claude/claude-opus-5-5.price_input", []string{"7.5"}); err != nil {
		t.Fatal(err)
	}
	if err := f.Set("capability.claude/claude-opus-5-5.source", []string{"owner contract"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][2]string{
		{"capability.claude/claude-opus-5-5.quality", "high"},
		{"capability.claude/claude-opus-5-5.pass_rate", "0.9"},
		{"capability.claude/claude-opus-5-5.price_input", "-1"},
		{"capability.openai/gpt.price_input", "1"},
	} {
		if err := f.Set(bad[0], []string{bad[1]}); err == nil {
			t.Errorf("set %s %s: want an error", bad[0], bad[1])
		}
	}
	c, err := f.Typed()
	if err != nil {
		t.Fatal(err)
	}
	fs, err := Facts(c)
	if err != nil {
		t.Fatal(err)
	}
	var got Fact
	for _, x := range fs {
		if x.Key() == "claude/claude-opus-5-5" {
			got = x
		}
	}
	if *got.PriceInput != 7.5 || *got.PriceOutput != 20 || got.Source != "owner contract" || got.From != FromConfig {
		t.Fatalf("override precedence: %+v", got)
	}
	_ = f.Delete("capability.claude/claude-opus-5-5.price_input")
	_ = f.Delete("capability.claude/claude-opus-5-5.source")
	c, _ = f.Typed()
	fs, _ = Facts(c)
	for _, x := range fs {
		if x.Key() == "claude/claude-opus-5-5" && (*x.PriceInput != 4 || x.From != FromDefaults) {
			t.Fatalf("delete should restore the default: %+v", x)
		}
	}
}
