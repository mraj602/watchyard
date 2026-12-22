package mover

import (
	"path/filepath"
	"strings"

	"github.com/mraj602/watchyard/internal/jsonedit"
)

// Trusted reports whether Claude Code under config folder dir trusts the workspace cwd
// (setup.md 8.6, Trust): projects[<cwd or a folder above it>].hasTrustDialogAccepted in its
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

// trusted reports whether the .claude.json at path trusts dir or a folder above it.
func trusted(path, dir string) bool {
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		if v, ok, err := jsonedit.Read(path, trustPointer(d)); err == nil && ok && strings.TrimSpace(string(v)) == "true" {
			return true
		}
		if d == filepath.Dir(d) {
			return false
		}
	}
}

func trustPointer(dir string) string {
	esc := strings.NewReplacer("~", "~0", "/", "~1").Replace(dir)
	return "/projects/" + esc + "/hasTrustDialogAccepted"
}
