package main

// A primary with no settings.json (a fresh Claude Code): the plan writes an empty one
// (setup.md 5.1).

import (
	"os"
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
	if _, err := os.Stat(h.Abs(".claude/settings.json")); err != nil {
		t.Fatal(err)
	}
	s.mustWy(t, "setup", "--undo", "--yes")
	if _, err := os.Lstat(h.Abs(".claude/settings.json")); !os.IsNotExist(err) {
		t.Errorf("undo left settings.json: %v", err)
	}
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
