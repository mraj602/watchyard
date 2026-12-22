package provider

import "testing"

func TestNativeAccounts(t *testing.T) {
	if !(AccountCfg{Key: "grok-1"}).Native() || (AccountCfg{Key: "two", Home: "/x"}).Native() {
		t.Fatal("Native follows Home")
	}
	// A login named for the CLI's own folder replaces the synthetic default.
	got := AccountsWithDefault([]AccountCfg{{Key: "grok-1"}, {Key: "grok-2", Home: "/g2"}})
	if len(got) != 2 || got[0].Key != "grok-1" || got[1].Key != "grok-2" {
		t.Fatalf("accounts = %+v", got)
	}
	// Without one the default is added.
	got = AccountsWithDefault([]AccountCfg{{Key: "two", Home: "/g2"}})
	if len(got) != 2 || got[0].Key != DefaultKey {
		t.Fatalf("accounts = %+v", got)
	}
	// "default" and "" are aliases of the native login.
	for _, k := range []string{"", "default", "grok-1"} {
		if a, ok := FindAccount(got2(), k); !ok || a.Key != "grok-1" {
			t.Fatalf("FindAccount(%q) = %+v %v", k, a, ok)
		}
	}
	if _, ok := FindAccount(got2(), "nope"); ok {
		t.Fatal("unknown key")
	}
}

func got2() []AccountCfg { return []AccountCfg{{Key: "grok-1"}, {Key: "grok-2", Home: "/g2"}} }
