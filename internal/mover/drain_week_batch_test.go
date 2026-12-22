package mover

import (
	"testing"
	"time"
)

// A drain's weekly total counts the lanes already on their way there until their expected
// end, not for CommittedRem: those pulled earlier in the same pass, and those just leased.
func TestDrainWeekCountsLanesOnTheirWayToTheirEnd(t *testing.T) {
	world := func() Input {
		d := acc("d", 5, 4*time.Hour, 60)
		d.DrainUntil, d.Ratio = t0.Add(30*time.Hour), 7
		d.W7.Reset = t0.Add(30 * time.Hour)
		x, y := lane("x", "src", 8, true), lane("y", "src", 7, true)
		x.Expected, y.Expected = 20*time.Hour, 20*time.Hour
		in := Input{Accounts: []Account{d, acc("src", 20, 3*time.Hour, 20)}, Sessions: []Session{x, y}}
		in.Params = DefaultParams
		return in
	}
	// One: 60 + 8 × 20 / 7 = 83. Both: 60 + 15 × 20 / 7 = 103, over the aim of 96.
	got := moved(plan(world()))
	if got["x"] != "d" || got["y"] != "" {
		t.Fatalf("two long lanes pulled in one pass: %v", got)
	}
	// A 20-hour lane just leased there takes the same room.
	in := world()
	in.Sessions = in.Sessions[:1]
	in.LaneRate = 8
	in.Granted = []Grant{{Session: "new", Account: "d", At: t0, Expected: 20 * time.Hour}}
	if got := moved(plan(in)); got["x"] != "" {
		t.Fatalf("pulled past a long lane just leased: %v", got)
	}
}
