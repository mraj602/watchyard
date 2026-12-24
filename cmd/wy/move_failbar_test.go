package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/mover"
)

// A session whose moves keep failing is kept off every account for longer after each failure
// (before: an hour every time, so it was stopped and restarted about twice an hour), and a
// move that works ends it. The owner is told once, at the third failure.
func TestMoveFailureBackoff(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	fail := func(ago time.Duration) mover.LogEntry {
		return mover.LogEntry{At: now.Add(-ago), SessionID: "s", To: "b", Error: "did not come up"}
	}
	barred := func(es ...mover.LogEntry) bool {
		w := &moveWorld{targets: map[string]mover.Target{"a": {}, "b": {}, "c": {}}, failedTo: map[string]map[string]bool{}}
		s := mover.Session{ID: "s", Account: "a", Barred: map[string]string{}}
		w.barFailed(&s, es, now)
		return s.Barred["c"] != ""
	}
	if barred(fail(30 * time.Minute)) {
		t.Error("one failure bars every account")
	}
	if !barred(fail(100*time.Minute), fail(50*time.Minute)) || barred(fail(3*time.Hour), fail(70*time.Minute)) {
		t.Error("two failures: an hour from the second")
	}
	// Three: two hours. Six: sixteen.
	if !barred(fail(5*time.Hour), fail(3*time.Hour), fail(110*time.Minute)) {
		t.Error("three failures: not barred for two hours")
	}
	six := []mover.LogEntry{fail(40 * time.Hour), fail(39 * time.Hour), fail(37 * time.Hour), fail(33 * time.Hour), fail(25 * time.Hour), fail(15 * time.Hour)}
	if !barred(six...) {
		t.Error("six failures: not barred for sixteen hours")
	}
	if barred(append(six, mover.LogEntry{At: now.Add(-time.Hour), SessionID: "s", To: "c"})...) {
		t.Error("a move that worked did not end the streak")
	}
	if failBar(40) != failBarMax {
		t.Error("no ceiling:", failBar(40))
	}

	var out bytes.Buffer
	e := moveEnv{}
	e.now, e.stdout = func() time.Time { return now }, &out
	e.dirs.State.Path = t.TempDir()
	st := mover.NewState(e.dirs.State.Path)
	w := &moveWorld{}
	l := mover.Launch{SessionID: "s", Name: "lane-a"}
	for i := 4; i > 0; i-- {
		if err := st.Append(fail(time.Duration(i) * time.Hour)); err != nil {
			t.Fatal(err)
		}
		w.failAlert(e, config.Defaults(), st, l)
	}
	if n := strings.Count(out.String(), "alert: "); n != 1 || !strings.Contains(out.String(), "lane-a 3 times in a row") {
		t.Fatalf("%d alerts: %q", n, out.String())
	}
}
