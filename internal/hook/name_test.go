package hook

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// record.md 4.1: a headless session's payload has no session_name; the record takes the
// registry's, so the hub does not name the session after its folder.
func TestSessionNameFromRegistry(t *testing.T) {
	sb := newSandbox(t)
	dir := filepath.Join(sb.env["CLAUDE_CONFIG_DIR"], "sessions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "700.json"), []byte(`{"pid":700,"sessionId":"sess-n1","name":"lane-orch"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	names := func() (out []string) {
		for _, r := range sb.ofKind("hook_event") {
			var s string
			_ = json.Unmarshal(r.Derived["session_name"], &s)
			out = append(out, s)
		}
		return out
	}
	sb.run("SessionStart", []byte(`{"session_id":"sess-n1","hook_event_name":"SessionStart"}`))
	sb.run("Stop", []byte(`{"session_id":"sess-other","hook_event_name":"Stop"}`))
	got := names()
	if len(got) != 2 || got[0]+","+got[1] != "lane-orch," && got[0]+","+got[1] != ",lane-orch" {
		t.Fatalf("names: %q", got)
	}
}
