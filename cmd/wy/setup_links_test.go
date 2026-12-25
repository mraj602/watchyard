package main

// `wy setup` when the primary's own items are links (setup.md 5.3).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mraj602/watchyard/internal/setup/detect/detecttest"
	"github.com/mraj602/watchyard/internal/setup/testtree"
)

func setupLinkedHome(t *testing.T) (*setupHome, func(rel string) string) {
	t.Helper()
	h := detecttest.New(t)
	abs := h.Abs
	for _, d := range []string{".local/bin", ".claude/projects", ".claude-2/projects"} {
		if err := os.MkdirAll(abs(d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return newSetupHome(t, h), abs
}

func putFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func putLink(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

func linkTo(t *testing.T, path, want string) {
	t.Helper()
	if got, err := os.Readlink(path); err != nil || got != want {
		t.Errorf("%s: link %q (%v), want %q", path, got, err, want)
	}
}

var linkedSetupArgs = []string{"setup", "--yes", "--hub", "later", "--no-timer", "--no-launchers"}

func TestSetupPrimaryItemsAreOwnLinks(t *testing.T) {
	s, abs := setupLinkedHome(t)
	putFile(t, abs("dot/settings.json"), `{"model":"x"}`)
	putFile(t, abs("dot/CLAUDE.md"), "memory\n")
	putFile(t, abs("dot/commands/a.md"), "a\n")
	putFile(t, abs(".claude-2/commands/b.md"), "b\n")
	for _, n := range []string{"settings.json", "CLAUDE.md", "commands"} {
		putLink(t, abs("dot/"+n), abs(".claude/"+n))
	}
	before := testtree.Take(t, s.root, snapOpts)
	s.mustWy(t, append(linkedSetupArgs, "--conflicts", "merge")...)
	for _, n := range []string{"settings.json", "CLAUDE.md", "commands"} {
		linkTo(t, abs(".claude/"+n), abs("dot/"+n))
		linkTo(t, abs(".claude-2/"+n), abs(".claude/"+n))
	}
	for _, f := range []string{"dot/commands/a.md", "dot/commands/b.md"} {
		if _, err := os.Stat(abs(f)); err != nil {
			t.Errorf("merge: %v", err)
		}
	}
	s.mustWy(t, "setup", "--undo", "--yes")
	testtree.Equal(t, before, testtree.Take(t, s.root, snapOpts))
}

// The primary's item links into another account's folder: that folder holds the only copy,
// and a link back would be a loop.
func TestSetupPrimaryLinksIntoAnotherAccount(t *testing.T) {
	s, abs := setupLinkedHome(t)
	if err := os.Remove(abs(".claude/projects")); err != nil {
		t.Fatal(err)
	}
	putFile(t, abs(".claude-2/projects/q/s.jsonl"), "{}\n")
	putFile(t, abs(".claude-2/CLAUDE.md"), "memory\n")
	putFile(t, abs(".claude-2/commands/sh/a.md"), "a\n")
	putLink(t, abs(".claude-2/projects"), abs(".claude/projects"))
	putLink(t, abs(".claude-2/CLAUDE.md"), abs(".claude/CLAUDE.md"))
	putLink(t, abs(".claude-2/commands/sh"), abs(".claude/commands"))
	out := s.mustWy(t, append(linkedSetupArgs, "--conflicts", "primary")...)
	if !strings.Contains(out, "would be a loop") {
		t.Errorf("no warning:\n%s", out)
	}
	for _, f := range []string{".claude/projects/q/s.jsonl", ".claude/CLAUDE.md", ".claude/commands/a.md"} {
		if _, err := os.Stat(abs(f)); err != nil {
			t.Errorf("%v", err)
		}
	}
	for _, n := range []string{".claude-2/projects", ".claude-2/CLAUDE.md", ".claude-2/commands"} {
		if fi, err := os.Lstat(abs(n)); err != nil || fi.Mode()&os.ModeSymlink != 0 {
			t.Errorf("%s: want it left as it was (%v)", n, err)
		}
	}
}

func TestSetupPrimaryLinkBroken(t *testing.T) {
	s, abs := setupLinkedHome(t)
	putLink(t, abs("dot/gone.md"), abs(".claude/CLAUDE.md"))
	out := s.mustWy(t, append(linkedSetupArgs, "--no-plugin")...)
	if !strings.Contains(out, "not there") {
		t.Errorf("no warning:\n%s", out)
	}
	linkTo(t, abs(".claude/CLAUDE.md"), abs("dot/gone.md"))
}

// One config folder under two names (a link to the primary, or to another account) is not two
// accounts to share between.
func TestSetupFolderIsALink(t *testing.T) {
	for _, target := range []string{".claude", ".claude-2"} {
		t.Run(target, func(t *testing.T) {
			s, abs := setupLinkedHome(t)
			putFile(t, abs(".claude/settings.json"), `{"model":"x"}`)
			putFile(t, abs(".claude-2/CLAUDE.md"), "memory\n")
			putFile(t, abs(".claude-2/projects/q/s.jsonl"), "{}\n")
			putLink(t, abs(target), abs(".claude-3"))
			before := testtree.Take(t, s.root, snapOpts)
			out := s.mustWy(t, linkedSetupArgs...)
			if !strings.Contains(out, "one folder under two names") {
				t.Errorf("no note:\n%s", out)
			}
			linkTo(t, abs(".claude-3"), abs(target))
			for _, f := range []string{".claude-2/CLAUDE.md", ".claude-2/projects/q/s.jsonl", ".claude/settings.json"} {
				if _, err := os.Stat(abs(f)); err != nil {
					t.Errorf("%v", err)
				}
			}
			s.mustWy(t, "account", "share", "--yes")
			s.mustWy(t, "setup", "--undo", "--yes")
			testtree.Equal(t, before, testtree.Take(t, s.root, snapOpts))
			// Removing the second name with --unshare leaves the folder it points to alone.
			s.mustWy(t, "setup", "--yes", "--hub", "later", "--no-timer", "--no-launchers")
			s.mustWy(t, "account", "remove", "~/.claude-3", "--unshare", "--yes")
			linkTo(t, abs(".claude-2/CLAUDE.md"), abs(".claude/CLAUDE.md"))
			linkTo(t, abs(".claude-2/settings.json"), abs(".claude/settings.json"))
			s.mustWy(t, "setup", "--undo", "--yes")
			s.mustWy(t, "setup", "--undo", "--yes")
			testtree.Equal(t, before, testtree.Take(t, s.root, snapOpts))
		})
	}
}

// The primary's item links to an item of another name in the other account.
func TestSetupPrimaryLinksToAnotherItem(t *testing.T) {
	s, abs := setupLinkedHome(t)
	putFile(t, abs(".claude/skills/one/SKILL.md"), "1\n")
	putFile(t, abs(".claude-2/skills/two/SKILL.md"), "2\n")
	putLink(t, "../.claude-2/skills", abs(".claude/commands"))
	s.mustWy(t, append(linkedSetupArgs, "--conflicts", "primary")...)
	linkTo(t, abs(".claude/commands"), "../.claude-2/skills")
	if _, err := os.Stat(abs(".claude/commands/two/SKILL.md")); err != nil {
		t.Errorf("the primary's own link is broken: %v", err)
	}
}

// Merging into a primary folder that is a link elsewhere must not break a relative link.
func TestSetupMergeKeepsRelativeLinksWorking(t *testing.T) {
	s, abs := setupLinkedHome(t)
	putFile(t, abs("deep/er/dot/skills/one/SKILL.md"), "1\n")
	putFile(t, abs("shared/two/SKILL.md"), "2\n")
	putFile(t, abs(".claude-2/skills/three/SKILL.md"), "3\n")
	putLink(t, "SKILL.md", abs(".claude-2/skills/three/again.md"))
	putLink(t, "../../shared/two", abs(".claude-2/skills/two"))
	putLink(t, abs("deep/er/dot/skills"), abs(".claude/skills"))
	out := s.mustWy(t, append(linkedSetupArgs, "--conflicts", "merge")...)
	if !strings.Contains(out, "relative link") {
		t.Errorf("no note:\n%s", out)
	}
	for _, f := range []string{".claude-2/skills/two/SKILL.md", ".claude/skills/three/again.md"} {
		if _, err := os.Stat(abs(f)); err != nil {
			t.Error(err)
		}
	}
}
