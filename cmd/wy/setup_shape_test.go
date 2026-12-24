package main

import (
	"os"
	"strings"
	"testing"

	"github.com/mraj602/watchyard/internal/setup/detect/detecttest"
)

// Valid JSON with a key of an unexpected type is not a broken file: setup warns and goes on,
// it must not refuse it as invalid JSON.
func TestSetupAcceptsOddSettingsShape(t *testing.T) {
	h := detecttest.Laptop(t)
	s := newSetupHome(t, h)
	if err := os.WriteFile(h.Abs(".claude/settings.json"), []byte(`{"hooks":{"Stop":{}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out := s.mustWy(t, "setup", "--yes", "--no-timer", "--hub", "later")
	if !strings.Contains(out, "wy setup — applied") {
		t.Fatalf("not applied:\n%s", out)
	}
}
