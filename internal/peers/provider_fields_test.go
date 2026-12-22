package peers_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mraj602/watchyard/internal/peers"
)

func TestListEntryProviderModelOptional(t *testing.T) {
	b, err := json.Marshal(peers.ListEntry{Session: "s1", Handle: "a@b"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "provider") || strings.Contains(string(b), "model") {
		t.Errorf("claude entry carries provider or model: %s", b)
	}
	b, _ = json.Marshal(peers.ListEntry{Session: "s2", Handle: "g@b", Provider: "grok", Model: "grok-4"})
	if !strings.Contains(string(b), `"provider":"grok"`) || !strings.Contains(string(b), `"model":"grok-4"`) {
		t.Errorf("hosted entry: %s", b)
	}
}

func TestEntriesCarryHostedProviderModel(t *testing.T) {
	dir := []peers.Session{
		{Handle: "g@m", Account: "grok", Provider: "grok", Model: "grok-4"},
		{Handle: "c@m", Account: "a1"},
	}
	got := peers.Env{}.Entries(dir, nil, true)
	if len(got) != 2 || got[0].Provider != "grok" || got[0].Model != "grok-4" || got[1].Provider != "" || got[1].Model != "" {
		t.Fatalf("entries %+v", got)
	}
}
