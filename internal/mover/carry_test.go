package mover

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mraj602/watchyard/internal/identity"
)

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A folder with its own projects/ gets the transcript and the session's folder; one that
// shares projects/ (a link, as wy account add makes) gets nothing; a stale copy is replaced.
func TestCarryTranscript(t *testing.T) {
	home := t.TempDir()
	a, b, c := filepath.Join(home, ".claude-4"), filepath.Join(home, ".claude-1"), filepath.Join(home, ".claude-2")
	write(t, filepath.Join(a, "projects", "-w", "s1.jsonl"), "line1\nline2\n")
	write(t, filepath.Join(a, "projects", "-w", "s1", "subagents", "x.jsonl"), "sub\n")
	write(t, filepath.Join(b, "projects", "-w", "s1.jsonl"), "stale\n")
	if err := os.MkdirAll(c, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(a, "projects"), filepath.Join(c, "projects")); err != nil {
		t.Fatal(err)
	}
	if err := CarryTranscript(a, b, "s1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(b, "projects", "-w", "s1.jsonl")); string(got) != "line1\nline2\n" {
		t.Fatalf("copy %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(b, "projects", "-w", "s1", "subagents", "x.jsonl")); string(got) != "sub\n" {
		t.Fatalf("side folder %q", got)
	}
	if err := CarryTranscript(a, c, "s1"); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(filepath.Join(c, "projects")); fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the shared projects link was replaced")
	}
	if err := CarryTranscript(a, b, "nope"); err != nil {
		t.Fatalf("no transcript: %v", err)
	}
}

// Trust is read only: the folder or one above it, per account.
func TestTrusted(t *testing.T) {
	home := t.TempDir()
	def, two := filepath.Join(home, ".claude"), filepath.Join(home, ".claude-2")
	for p, body := range map[string]string{
		filepath.Join(home, ".claude.json"): `{"projects":{"/d":{"hasTrustDialogAccepted":true}}}`,
		filepath.Join(two, ".claude.json"):  `{"projects":{"/w":{"hasTrustDialogAccepted":true},"/no":{"hasTrustDialogAccepted":false}}}`,
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		dir, cwd string
		want     bool
	}{{two, "/w/sub", true}, {two, "/no", false}, {two, "/d", false}, {def, "/d/x", true}, {def, "/w", false}} {
		if got := Trusted(c.dir, c.cwd); got != c.want {
			t.Errorf("Trusted(%s, %s) = %v", c.dir, c.cwd, got)
		}
	}
}

// A linked worktree beside its repository is trusted through it, as Claude Code does.
func TestTrustedWorktree(t *testing.T) {
	home := t.TempDir()
	acc, repo, wt := filepath.Join(home, ".claude-2"), filepath.Join(home, "repo"), filepath.Join(home, "wt")
	write(t, filepath.Join(repo, ".git", "worktrees", "wt", "commondir"), "../..\n")
	write(t, filepath.Join(wt, ".git"), "gitdir: "+filepath.Join(repo, ".git", "worktrees", "wt")+"\n")
	write(t, filepath.Join(wt, "sub", "x"), "")
	if write(t, filepath.Join(acc, ".claude.json"), `{"projects":{}}`); Trusted(acc, wt) {
		t.Error("trusted with no trust recorded")
	}
	write(t, filepath.Join(acc, ".claude.json"), `{"projects":{"`+repo+`":{"hasTrustDialogAccepted":true}}}`)
	if !Trusted(acc, wt) || !Trusted(acc, filepath.Join(wt, "sub")) {
		t.Error("the worktree of a trusted repository is not trusted")
	}
	// A repository of its own beside it is not.
	write(t, filepath.Join(home, "other", ".git", "HEAD"), "")
	if Trusted(acc, filepath.Join(home, "other")) {
		t.Error("another repository is trusted")
	}
}

func TestJobFlags(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "jobs", "fd7a3b01", "state.json"), `{"providerEnv": {"X": "y"}, "respawnFlags": ["--model", "haiku", "-n", "lane-c"]}`)
	fl, ok := jobFlags(identity.OSFS{}, dir, "fd7a3b01")
	if !ok || strings.Join(fl, " ") != "--model haiku -n lane-c" {
		t.Fatalf("flags %q %v", fl, ok)
	}
	if _, ok := jobFlags(identity.OSFS{}, dir, "../x"); ok {
		t.Fatal("a bad job id was read")
	}
	if got := KeptArgs([]string{"--bg-spare"}); len(got) != 0 {
		t.Fatalf("spare flag kept: %q", got)
	}
}
