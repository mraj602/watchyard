package mover

import (
	"testing"
	"time"
)

// A drain stops pulling when the lanes committed to the account would take its week over the
// aim before the reset, though that is further off than WeekSpan; and only then.
func TestDrainPullStopsAtWeeklyAim(t *testing.T) {
	world := func(level7 float64, expected time.Duration) Input {
		d := acc("d", 5, 4*time.Hour, level7)
		d.DrainUntil, d.Ratio, d.Rate = t0.Add(30*time.Hour), 7, 8
		d.W7.Reset = t0.Add(30 * time.Hour)
		on := lane("on", "d", 8, true)
		on.Expected = expected
		elsewhere := lane("x", "src", 6, true)
		elsewhere.Expected = expected
		in := Input{Accounts: []Account{d, acc("src", 20, 3*time.Hour, 20)}, Sessions: []Session{on, elsewhere}}
		in.Params = DefaultParams
		return in
	}
	// 80 + (8 + 6) × 20 h / 7 = 120: over the aim of 96, far past the 5 hours the trigger looks.
	if got := moved(plan(world(80, 20*time.Hour))); got["x"] != "" {
		t.Fatalf("pulled onto a week that passes its aim: %v", got)
	}
	// 80 + (8 + 6) × 3 h / 7 = 86: it ends under its aim, so the pull goes on.
	if got := moved(plan(world(80, 3*time.Hour))); got["x"] != "d" {
		t.Fatalf("a drain ending under its aim stalled: %v", got)
	}
	// Unknown lengths count for CommittedRem only, not to the reset (84 + 14 × 30 / 7 = 144).
	if got := moved(plan(world(84, 0))); got["x"] != "d" {
		t.Fatalf("unknown lengths stalled the drain: %v", got)
	}
	// An aim and cap of 100 never let the committed week pass 100.
	in := world(80, 10*time.Hour) // 80 + 14 × 10 / 7 = 100
	in.Accounts[0].Cap7, in.Params.DrainAim7, in.Params.DrainCapMax7 = 100, 100, 100
	in.Sessions[1].Expected = 11 * time.Hour // 80 + (80 + 66) / 7 = 100.9
	if got := moved(plan(in)); got["x"] != "" {
		t.Fatalf("over 100: %v", got)
	}
}

// A session moved to the drained account and still restarting counts in its week to the end
// its move log line carries, not for one hour.
func TestDrainCountsRestartingSessionToItsEnd(t *testing.T) {
	d := acc("d", 5, 4*time.Hour, 80)
	d.DrainUntil, d.Ratio, d.Rate = t0.Add(30*time.Hour), 7, 0
	d.W7.Reset = t0.Add(30 * time.Hour)
	elsewhere := lane("x", "src", 6, true)
	elsewhere.Expected = 2 * time.Hour
	end := t0.Add(20 * time.Hour)
	log := []LogEntry{{At: t0.Add(-time.Minute), SessionID: "r", From: "src", To: "d", Rate: 8, RateKnown: true, ExpectEnd: &end}}
	in := Input{Accounts: []Account{d, acc("src", 20, 3*time.Hour, 20)}, Sessions: []Session{elsewhere}, Recent: Records(log)}
	in.Params = DefaultParams
	// 80 + (8 × 20 h + 6 × 2 h) / 7 = 105: over the aim.
	if got := moved(plan(in)); got["x"] != "" {
		t.Fatalf("pulled onto a week the restarting session already fills: %v", got)
	}
	// An older line with no end: 80 + (8 + 12) / 7 = 83, the pull goes on.
	log[0].ExpectEnd = nil
	in.Recent = Records(log)
	if got := moved(plan(in)); got["x"] != "d" {
		t.Fatalf("unknown end: %v", got)
	}
}
