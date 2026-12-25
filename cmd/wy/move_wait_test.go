package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/mover"
)

// Live (2026-11-25 03:54-04:00): a pass with three mid-turn moves waited for each step in
// turn and held the pass lock, so no pass ran for 6 minutes. The waits now run side by side,
// a pass waits at most account.move_pass_wait_s in all, a session still inside its step waits
// on in the next pass (until move_step_wait_min in all), and the pass lock is released once
// the pass has planned: the next pass runs and leaves the waiting sessions alone.
func TestMoveWaitsSideBySide(t *testing.T) {
	const a, b = "5e55a0a0-0000-4000-8000-000000000001", "5e55a0b0-0000-4000-8000-000000000002"
	defer func(d time.Duration) { mover.StepPoll = d }(mover.StepPoll)
	mover.StepPoll = 10 * time.Millisecond
	f, h, run := moveFixture(t, 70, "busy")
	pinSession(t, f, "busy")
	f.hookEvents(a, "UserPromptSubmit")
	f.hookEvents(b, "UserPromptSubmit")
	f.fiveReset(3 * time.Hour)
	f.set("account.smart_switch_scope", "sessions:5e55a0a0,5e55a0b0")
	moveTestVars[moveTestEnv] = `{"rates":{"5e55a0a0":8,"5e55a0b0":8},"spike_passes":1}` // 70 + 3 h × 16 = 118
	t.Cleanup(func() { delete(moveTestVars, moveTestEnv) })
	f.set("account.smart_switch", "on")
	f.set("account.move_step_wait_min", "5")
	f.set("account.move_pass_wait_s", "2")
	st := mover.NewState(f.dirs.State.Path)
	_ = st.RecordStep(a, "toolu_a", "pre", "Bash", "make test", time.Now())
	_ = st.RecordStep(b, "toolu_b", "pre", "Bash", "make lint", time.Now())
	// waitFile is where a mid-turn move's wait start is kept (mover.State.WaitStarted). No
	// time limit below depends on how fast a pass runs: a loaded machine takes seconds.
	waitFile := func(id string) string { return filepath.Join(f.dirs.State.Path, "move", "waits", id) }
	began := func(id string) (time.Time, bool) {
		raw, err := os.ReadFile(waitFile(id))
		if err != nil {
			return time.Time{}, false
		}
		at, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(raw)))
		return at, err == nil
	}

	// Pass 1: both wait, side by side, then wait on.
	var out1 string
	done := make(chan struct{})
	go func() { defer close(done); out1, _, _ = run("--auto") }()
	// Pass 2 starts once pass 1 waits (both wait records are there, so it has planned and
	// released the pass lock): it is not blocked and leaves both sessions alone.
	var atA, atB time.Time
	for stop := time.Now().Add(time.Minute); ; time.Sleep(5 * time.Millisecond) {
		var okA, okB bool
		atA, okA = began(a)
		atB, okB = began(b)
		if okA && okB {
			break
		}
		select {
		case <-done:
			t.Fatalf("pass 1 ended without both waiting:\n%s", out1)
		default:
		}
		if time.Now().After(stop) {
			t.Fatal("pass 1 never waited for both sessions")
		}
	}
	// One after the other, the second wait would start a whole pass share after the first.
	if gap := atA.Sub(atB).Abs(); gap >= 2*time.Second {
		t.Fatalf("the waits did not run side by side: started %s apart", gap)
	}
	out2, _, _ := run("--auto")
	<-done
	if len(h.calls) != 0 {
		t.Fatalf("moved inside the wait: calls %q\n%s", h.calls, out1)
	}
	if strings.Count(out1, "the next pass waits on") != 2 {
		t.Fatalf("pass 1:\n%s", out1)
	}
	if strings.Contains(out2, "Another Smart Account Switch pass") || strings.Contains(out2, "moved") {
		t.Fatalf("pass 2 blocked or moved:\n%s", out2)
	}

	// Pass 3, after the 5 minutes in all (both wait starts set 6 minutes back): both moved
	// inside their steps, named.
	for _, id := range []string{a, b} {
		old := time.Now().Add(-6 * time.Minute).UTC().Format(time.RFC3339Nano)
		if err := os.WriteFile(waitFile(id), []byte(old), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out3, _, _ := run("--auto")
	if strings.Count(out3, "moved anyway") != 2 || strings.Count(out3, "moved 5e55") != 2 {
		t.Fatalf("pass 3:\n%s\ncalls %q", out3, h.calls)
	}
}
