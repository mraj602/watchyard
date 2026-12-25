package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/mover"
	"github.com/mraj602/watchyard/internal/paths"
)

// The switch was just turned on: a mid-turn session may be inside a step that began while the
// hooks recorded nothing. The pass leaves it for the next one, up to the step wait in all, and
// removes the marker itself (wy tick may not run).
func TestMoveWaitsAfterSwitchOn(t *testing.T) {
	const sid = "5e55a0a0-0000-4000-8000-000000000001"
	f, h, run := moveFixture(t, 60, "busy")
	f.hookEvents(sid, "UserPromptSubmit")
	f.fiveReset(3 * time.Hour)
	injectRates(t, f, `{"rates":{"5e55a0a0":20},"spike_passes":1}`)
	f.set("account.smart_switch", "on")
	st := mover.NewState(f.dirs.State.Path)
	if err := st.SetStepsOff(true); err != nil {
		t.Fatal(err)
	}
	out, _, _ := run("--auto")
	if len(h.calls) != 0 || !strings.Contains(out, "it may be inside one") {
		t.Fatalf("moved with its steps unknown: %q %v", out, h.calls)
	}
	if _, err := os.Stat(filepath.Join(st.Dir, "steps-off")); err == nil {
		t.Fatal("the marker stays with the switch on")
	}
	// The step wait is over: moved, as any session whose steps are unknown.
	ago := time.Now().Add(-4 * time.Minute)
	if err := os.WriteFile(filepath.Join(st.Dir, "waits", sid), []byte(ago.UTC().Format(time.RFC3339Nano)), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, _, _ = run("--auto"); !strings.Contains(out, "moved 5e55") {
		t.Fatalf("never moved: %q", out)
	}
}

// A config.toml that cannot be read does not say the switch is off.
func TestTickStepsConfigUnreadable(t *testing.T) {
	var d paths.Dirs
	d.State.Path, d.Config.Path = t.TempDir(), t.TempDir()
	marker := filepath.Join(d.State.Path, "move", "steps-off")
	tick := func(toml string) bool {
		if err := os.WriteFile(filepath.Join(d.Config.Path, "config.toml"), []byte(toml), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, cerr := tickConfig(d)
		if err := tickSteps(d, cfg, cerr); err != nil {
			t.Fatal(err)
		}
		_, err := os.Stat(marker)
		return err == nil
	}
	if tick("[account\n") || tick("[account]\nsmart_switch = true\n") {
		t.Fatal("marker written without the switch being off")
	}
	if !tick("[account]\nsmart_switch = false\n") || !tick("[account\n") {
		t.Fatal("switch off: no marker")
	}
	if tick("[account]\nsmart_switch = true\n") {
		t.Fatal("switch on: marker stays")
	}
}
