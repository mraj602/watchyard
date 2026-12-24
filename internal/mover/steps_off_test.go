package mover

import (
	"testing"
	"time"
)

// steps-off drops the recorded steps and is not written while a move holds a session's lock.
func TestSetStepsOff(t *testing.T) {
	st := NewState(t.TempDir())
	if err := st.RecordStep("s1", "t1", "pre", "Bash", "ls", time.Now()); err != nil {
		t.Fatal(err)
	}
	unlock, ok, err := st.SessionLock("s1")
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := st.SetStepsOff(true); err != nil {
		t.Fatal(err)
	}
	if !st.StepNow("s1", time.Now()).In {
		t.Fatal("dropped under a waiting move")
	}
	unlock()
	if err := st.SetStepsOff(true); err != nil {
		t.Fatal(err)
	}
	if st.StepNow("s1", time.Now()).Known {
		t.Fatal("stale steps kept")
	}
}
