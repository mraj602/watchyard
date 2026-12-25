package config

import (
	"reflect"
	"strings"
	"testing"
)

// Every field of a next.accounts.<key> table must be settable with `wy config set`
// (drain_ignore_5h was in the struct and the spec but refused).
func TestEveryNextAccountFieldIsSettable(t *testing.T) {
	typ := reflect.TypeOf(NextAccount{})
	for i := 0; i < typ.NumField(); i++ {
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("toml"), ",")
		if _, ok := nextAccountFields[name]; !ok {
			t.Errorf("next.accounts.<account>.%s cannot be set", name)
		}
	}
	f, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Set("next.accounts.work.drain_ignore_5h", []string{"true"}); err != nil {
		t.Fatal(err)
	}
	c, err := f.Typed()
	if err != nil || !c.Next.Accounts["work"].DrainIgnore5h {
		t.Fatalf("drain_ignore_5h after set: %v %+v", err, c.Next.Accounts["work"])
	}
	if err := f.Set("next.accounts.work.drain_ignore_5h", []string{"maybe"}); err == nil {
		t.Fatal("want an error for a non-boolean")
	}
}
