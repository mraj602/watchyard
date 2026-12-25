package main

// A primary with no settings.json (a fresh Claude Code): the plan writes an empty one
// (setup.md 5.1).

import (
	"os"
	"path/filepath"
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
	if fi, err := os.Stat(h.Abs(".claude/settings.json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v (%v), want 0600", fi.Mode(), err)
	}
	// One run does it all: nothing is left for a second one.
	if !strings.Contains(string(b), "statusLine") {
		t.Errorf("no status line:\n%s", b)
	}
	if out := s.mustWy(t, "setup", "--yes", "--hub", "later", "--no-timer"); !strings.HasPrefix(out, "0 changes") {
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

// Another account has items the primary lacks: they stay where they are, and the new folder
// is made without them (setup.md 5.6).
func TestAccountAddWhenOnlyAnotherAccountHasAnItem(t *testing.T) {
	s, h := freshHome(t)
	for p, c := range map[string]string{".claude/settings.json": "{}", ".claude-2/settings.json": "{}",
		".claude-2/CLAUDE.md": "memory\n", ".claude-2/skills/a/SKILL.md": "a\n"} {
		if err := os.MkdirAll(filepath.Dir(h.Abs(p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(h.Abs(p), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out := s.mustWy(t, "account", "add", "work", "--yes", "--no-login")
	if !strings.Contains(out, "CLAUDE.md, skills") {
		t.Errorf("no note about the items left out:\n%s", out)
	}
	for _, p := range []string{".claude-2/CLAUDE.md", ".claude-2/skills"} {
		if fi, err := os.Lstat(h.Abs(p)); err != nil || fi.Mode()&os.ModeSymlink != 0 {
			t.Errorf("%s was changed (%v)", p, err)
		}
	}
	if _, err := os.Lstat(h.Abs(".claude-3/CLAUDE.md")); !os.IsNotExist(err) {
		t.Errorf("new folder has a CLAUDE.md: %v", err)
	}
	// Sharing afterwards gives it to every account.
	s.mustWy(t, "account", "share", "--yes")
	if got, err := os.ReadFile(h.Abs(".claude-3/CLAUDE.md")); err != nil || string(got) != "memory\n" {
		t.Errorf("after share: %q %v", got, err)
	}
}

// The same for settings.json, which the plugin needs: refused before anything changes.
func TestAccountAddWhenOnlyAnotherAccountHasSettings(t *testing.T) {
	s, h := freshHome(t)
	if err := os.MkdirAll(h.Abs(".claude-2/projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.Abs(".claude-2/settings.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, errOut, code := s.wy(t, "", "account", "add", "work", "--yes", "--no-login")
	if code != exitUsage || !strings.Contains(errOut, "wy account share") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if _, err := os.Lstat(h.Abs(".claude-3")); !os.IsNotExist(err) {
		t.Errorf("folder made: %v", err)
	}
	s.mustWy(t, "account", "share", "--yes")
	s.mustWy(t, "account", "add", "work", "--yes", "--no-login")
}
