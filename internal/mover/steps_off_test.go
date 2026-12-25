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
	if st.StepsNew(time.Now(), time.Minute) {
		t.Fatal("steps recorded while off")
	}
	for range 2 { // the second finds no marker
		if err := st.SetStepsOff(false); err != nil {
			t.Fatal(err)
		}
	}
	if !st.StepsNew(time.Now(), time.Minute) || st.StepsNew(time.Now().Add(2*time.Minute), time.Minute) {
		t.Fatal("when recording began again is not kept")
	}
}
