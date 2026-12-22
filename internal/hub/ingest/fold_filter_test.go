package ingest

import (
	"encoding/json"
	"testing"
)

// The byte check that skips other sessions' list items must never skip the session's own.
func TestPlainJSON(t *testing.T) {
	for id, want := range map[string]bool{"eeeeeeee-0000-4000-8000-000000000001": true, "s_1": true, "": false,
		"a<b": false, `a"b`: false, "a b": false, "é": false} {
		if got := plainJSON(id); got != want {
			t.Errorf("plainJSON(%q) = %v", id, got)
		}
		if b, err := json.Marshal(id); want && (err != nil || string(b) != `"`+id+`"`) {
			t.Errorf("%q is encoded as %s", id, b)
		}
	}
}
