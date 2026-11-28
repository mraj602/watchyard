package config

import (
	"testing"
	"time"
)

func TestTaskAndCapabilityKeys(t *testing.T) {
	c := Defaults()
	if len(c.Tasks.Kinds) != len(DefaultTaskKinds) || !c.ValidTaskKind("bounded-fix") || c.ValidTaskKind("poetry") {
		t.Fatalf("default kinds %v", c.Tasks.Kinds)
	}
	dir := t.TempDir()
	f, _ := Load(dir)
	for _, kv := range [][]string{
		{"tasks.kinds", "db", "poetry"},
		{"tasks.min_samples", "3"},
		{"tasks.window", "7d"},
		{"tasks.defaults.db", "grok/grok-4.7"},
		{"capability.agy/gemini-4-hydrogen-high.price_input", "1.25"},
		{"capability.agy/gemini-4-hydrogen-high.price_note", "owner estimate"},
		{"capability.grok/grok-4.7.disabled", "true"},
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
	c, err = f.Typed()
	if err != nil {
		t.Fatal(err)
	}
	if !c.ValidTaskKind("poetry") || c.ValidTaskKind("camera") || c.Tasks.MinSamples != 3 ||
		c.Tasks.Defaults["db"] != "grok/grok-4.7" {
		t.Fatalf("tasks %+v", c.Tasks)
	}
	if w, err := ParseTaskWindow(c.Tasks.Window); err != nil || w != 7*24*time.Hour {
		t.Fatalf("window %q %v", c.Tasks.Window, err)
	}
	g := c.Capability["agy/gemini-4-hydrogen-high"]
	if g.PriceInput == nil || *g.PriceInput != 1.25 || g.PriceNote != "owner estimate" {
		t.Fatalf("capability %+v", g)
	}
	if d := c.Capability["grok/grok-4.7"].Disabled; d == nil || !*d {
		t.Fatal("disabled override")
	}
	for _, kv := range [][]string{
		{"tasks.kinds", "Not A Kind"},
		{"tasks.window", "soon"},
		{"tasks.window", "-3d"},
		{"capability.openai/gpt.price_input", "1"},
		{"capability.agy/x.quality", "high"},
		{"capability.agy/x.price_input", "cheap"},
	} {
		if err := f.Set(kv[0], kv[1:]); err == nil {
			t.Errorf("set %v accepted", kv)
		}
	}
}
