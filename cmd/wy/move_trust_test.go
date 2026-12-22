package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/doctor"
	"github.com/mraj602/watchyard/internal/identity"
	"github.com/mraj602/watchyard/internal/mover"
)

// A session that needs a move and finds its folder untrusted on the only other account: --plan
// says what to do, a pass tells the owner once a day, and wy doctor has the folder.
func TestMoveTellsUntrustedFolder(t *testing.T) {
	f, h, run := moveFixture(t, 100, "busy")
	trustDir(t, filepath.Join(f.home, ".claude-2"), "/elsewhere")
	f.hookEvents("5e55a0a0-0000-4000-8000-000000000001", "UserPromptSubmit", "StopFailure:rate_limit")
	f.set("account.smart_switch", "on")
	const advice = "open claude once in /work on claude-2 and accept the trust question"

	out, errOut, code := run("--plan")
	if code != 0 || !strings.Contains(out, "to let claude-2 take it: "+advice) {
		t.Fatalf("plan: %d %q %q", code, out, errOut)
	}
	out, errOut, code = run("--auto")
	for _, want := range []string{"alert: Smart Account Switch could not use claude-2 for lane-a", "the folder /work is not trusted there",
		"it stays on claude", advice} {
		if !strings.Contains(out, want) {
			t.Fatalf("pass: no %q: %d %q %q", want, code, out, errOut)
		}
	}
	if out, _, _ = run("--auto"); strings.Contains(out, "alert: Smart Account Switch could not use") || len(h.calls) != 0 {
		t.Fatalf("second pass: %q %q", out, h.calls)
	}

	e := moveEnv{nextEnv: nextEnv{home: f.home, dirs: f.dirs, getenv: func(string) string { return "" }, now: func() time.Time { return nextNow },
		environ: func() []string { return nil }, authRun: f.authStatus},
		sys: &mover.Sys{FS: identity.OSFS{}, Proc: moveProc{100: {90, 5}, 90: {1, 1}}, State: mover.NewState(f.dirs.State.Path),
			Cmdline: func(int) []string { return moveArgv }, Panes: func() map[int]string { return nil }}, host: h, tags: func() map[string][]string { return nil }}
	got := untrustedFolders(e)()
	if len(got) != 1 || got[0] != (doctor.UntrustedFolder{Folder: "/work", Account: "claude-2"}) {
		t.Fatalf("doctor folders: %+v", got)
	}
}

func TestTildePath(t *testing.T) {
	for dir, want := range map[string]string{"/h/u": "~", "/h/u/p": "~/p", "/h/ux": "/h/ux", "/work": "/work"} {
		if got := tildePath("/h/u", dir); got != want {
			t.Errorf("%s: %q, want %q", dir, got, want)
		}
	}
}
