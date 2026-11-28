package config

import "testing"

func TestAgentSurfaceKeys(t *testing.T) {
	c := Defaults()
	if c.Next.MayLaunch || !c.Hook.ProvidersLine {
		t.Fatalf("may_launch defaults off, providers_line on: %+v %+v", c.Next, c.Hook)
	}
	dir := t.TempDir()
	f, _ := Load(dir)
	for _, kv := range [][]string{{"next.may_launch", "true"}, {"hook.providers_line", "true"}} {
		if err := f.Set(kv[0], kv[1:]); err != nil {
			t.Fatalf("set %v: %v", kv, err)
		}
	}
	if err := f.Set("hook.providers_line", []string{"maybe"}); err == nil {
		t.Fatal("non-bool accepted")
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
	if !c.Next.MayLaunch || !c.Hook.ProvidersLine {
		t.Fatalf("round trip: %+v %+v", c.Next, c.Hook)
	}
	if v, err := f.Get("hook.providers_line"); err != nil || v != true {
		t.Fatalf("get %v %v", v, err)
	}
}
