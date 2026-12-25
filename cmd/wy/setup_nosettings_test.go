package main

// A primary with no settings.json (a fresh Claude Code): the plan writes an empty one
// (setup.md 5.1).

import (
	"os"
	"strings"
	"testing"

	"github.com/mraj602/watchyard/internal/setup/detect/detecttest"
)

func freshHome(t *testing.T) (*setupHome, *detecttest.Home) {
	t.Helper()
	h := detecttest.New(t)
	if err := os.MkdirAll(h.Abs(".claude/projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.Abs(".claude/.claude.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	return newSetupHome(t, h), h
}

func TestSetupWritesMissingSettings(t *testing.T) {
	s, h := freshHome(t)
	s.mustWy(t, "setup", "--yes", "--hub", "later", "--no-timer")
	b, err := os.ReadFile(h.Abs(".claude/settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	// One run does it all: nothing is left for a second one.
	if !strings.Contains(string(b), "statusLine") {
		t.Errorf("no status line:\n%s", b)
	}
	if out := s.mustWy(t, "setup", "--yes", "--hub", "later", "--no-timer"); !strings.Contains(out, "0 changes") {
		t.Errorf("second run: %s", out)
	}
	s.mustWy(t, "setup", "--undo", "--yes")
	if _, err := os.Lstat(h.Abs(".claude/settings.json")); !os.IsNotExist(err) {
		t.Errorf("undo left settings.json: %v", err)
	}
}

// `wy account add` where `wy setup` never ran: the plugin's marketplace is added before the
// plugin is installed.
func TestAccountAddBeforeSetup(t *testing.T) {
	s, h := freshHome(t)
	if err := os.WriteFile(h.Abs(".claude/settings.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.mustWy(t, "account", "add", "work", "--yes", "--no-login")
}

func TestAccountAddWithoutPrimarySettings(t *testing.T) {
	s, h := freshHome(t)
	s.mustWy(t, "account", "add", "work", "--yes", "--no-login")
	if got, err := os.Readlink(h.Abs(".claude-2/settings.json")); err != nil || got != h.Abs(".claude/settings.json") {
		t.Fatalf("settings.json of the new folder: %q %v", got, err)
	}
	if _, err := os.Stat(h.Abs(".claude-2/settings.json")); err != nil {
		t.Fatal(err)
	}
}
