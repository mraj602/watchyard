package ccjobs

import (
	"strings"
	"testing"
)

func TestParsePins(t *testing.T) {
	ids, err := ParsePins([]byte(`["48d8d877","2abbe6d1"," ","48d8d877"]`))
	if err != nil || strings.Join(ids, ",") != "48d8d877,2abbe6d1" {
		t.Fatalf("ids %v %v", ids, err)
	}
	for _, bad := range []string{`{"a":1}`, `[1,2]`, `not json`, ``} {
		if _, err := ParsePins([]byte(bad)); err == nil {
			t.Fatalf("%q parsed", bad)
		}
	}
}

func TestPinnedPrefix(t *testing.T) {
	pins := []string{"48d8d877", "2abbe6d1"}
	for id, want := range map[string]bool{
		"2abbe6d1-1111-4000-8000-000000000000": true,
		"48d8d877":                             true,
		"2abbe6d2-1111-4000-8000-000000000000": false,
		"x2abbe6d1":                            false,
	} {
		if got := Pinned(pins, id); got != want {
			t.Fatalf("%s: %v", id, got)
		}
	}
	if Pinned([]string{""}, "abc") || Pinned(nil, "abc") {
		t.Fatal("an empty pin matched")
	}
}

// A missing file is no pins and no warning; an unparsable one is no pins and a warning; a
// change is read again (mtime/size cache).
