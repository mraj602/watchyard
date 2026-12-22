package mover

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/mraj602/watchyard/internal/jsonedit"
)

// Trusted reports whether Claude Code under config folder dir trusts the workspace cwd
// (setup.md 8.6, Trust): projects[<cwd, a folder above it, or a worktree's main repository>].hasTrustDialogAccepted in its
// .claude.json (for ~/.claude also ~/.claude.json, which it reads with CLAUDE_CONFIG_DIR
// unset). Only that key is read, and nothing is written.
func Trusted(dir, cwd string) bool {
	if trusted(filepath.Join(dir, ".claude.json"), cwd) {
		return true
	}
	return filepath.Base(dir) == ".claude" && trusted(filepath.Join(filepath.Dir(dir), ".claude.json"), cwd)
}

// Untrusted is why a destination whose folder is not trusted cannot take a session.
const Untrusted = "the folder is not trusted there (run claude in it on that account and accept the trust question once)"

// TrustAdvice is what the owner does so that an account can take the sessions of folder.
func TrustAdvice(folder, account string) string {
	return "open claude once in " + folder + " on " + account + " and accept the trust question"
}

// trusted reports whether the .claude.json at path trusts dir, a folder above it, or the main
// repository dir is a worktree of.
func trusted(path, dir string) bool {
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		if v, ok, err := jsonedit.Read(path, trustPointer(d)); err == nil && ok && strings.TrimSpace(string(v)) == "true" {
			return true
		}
		if d == filepath.Dir(d) {
			break
		}
	}
	main := mainRepo(dir)
	if main == "" {
		return false
	}
	v, ok, err := jsonedit.Read(path, trustPointer(main))
	return err == nil && ok && strings.TrimSpace(string(v)) == "true"
}

// mainRepo is the main repository's folder when dir is in a linked git worktree ("" when it
// is not): Claude Code takes the worktree as trusted when that folder is (seen with 2.1.354).
func mainRepo(dir string) string {
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		fi, err := os.Lstat(filepath.Join(d, ".git"))
		switch {
		case err == nil && !fi.Mode().IsRegular():
			return "" // a repository of its own
		case err == nil:
			b, _ := os.ReadFile(filepath.Join(d, ".git"))
			git, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
			if !ok {
				return ""
			}
			if !filepath.IsAbs(git) {
				git = filepath.Join(d, git)
			}
			b, err := os.ReadFile(filepath.Join(git, "commondir")) // a submodule has none
			if err != nil {
				return ""
			}
			common := strings.TrimSpace(string(b))
			if !filepath.IsAbs(common) {
				common = filepath.Join(git, common)
			}
			if filepath.Base(common) != ".git" {
				return "" // a bare repository
			}
			return filepath.Dir(common)
		case d == filepath.Dir(d):
			return ""
		}
	}
}

func trustPointer(dir string) string {
	esc := strings.NewReplacer("~", "~0", "/", "~1").Replace(dir)
	return "/projects/" + esc + "/hasTrustDialogAccepted"
}
