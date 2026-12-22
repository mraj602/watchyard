//go:build linux

package mover

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A started session runs through systemd-run in its own scope, or as before without one.
func TestStartInOwnScope(t *testing.T) {
	reset := func() { scope.Lock(); scope.known, scope.prefix = false, nil; scope.Unlock() }
	t.Cleanup(reset)
	for _, c := range []struct {
		name, script string
		scoped       bool
	}{
		{"scope", "#!/bin/sh\necho \"$@\" >>\"$SCOPE_LOG\"\nwhile [ \"$1\" != -- ]; do shift; done\nshift\nexec \"$@\"\n", true},
		{"no user manager", "#!/bin/sh\nexit 1\n", false},
	} {
		reset()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "systemd-run"), []byte(c.script), 0o700); err != nil {
			t.Fatal(err)
		}
		calls, log := filepath.Join(dir, "calls"), filepath.Join(dir, "log")
		t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin:/bin")
		t.Setenv("SCOPE_LOG", calls)
		if err := (RealHost{}).StartWait(dir, []string{"echo", "$HOME here"}, log, 10*time.Second); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if b, _ := os.ReadFile(log); string(b) != "$HOME here\n" {
			t.Fatalf("%s: output %q", c.name, b)
		}
		b, _ := os.ReadFile(calls)
		if got := strings.Contains(string(b), "--user --scope --collect --quiet --description=Watchyard: a moved session --expand-environment=no -- echo"); got != c.scoped {
			t.Fatalf("%s: calls %q", c.name, b)
		}
	}
}

// EndLaunch ends a launch that StartWait stopped waiting for.
func TestEndLaunch(t *testing.T) {
	dir := t.TempDir()
	log, mark := filepath.Join(dir, "log"), filepath.Join(dir, "mark")
	h := RealHost{}
	if err := h.StartWait(dir, []string{"sh", "-c", "sleep 1; touch " + mark}, log, 50*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	h.EndLaunch(log)
	h.EndLaunch(log) // nothing left: no-op
	time.Sleep(1200 * time.Millisecond)
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("the launch went on")
	}
}
