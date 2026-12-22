package mover

import (
	"math"
	"testing"
	"time"
)

// Where FarRate (the mean of meter and readings) meets sessions that are young or end early.
func TestFarBurnYoungAndEndingSessions(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	a := Account{Key: "a", Label: "a", LoggedIn: true, W5: Window{Level: 20, Reset: now.Add(4 * time.Hour)}, W7: Window{Level: 10, Reset: now.Add(72 * time.Hour)},
		Ratio: 8, Rate: 40, Meter: 40, FarRate: 22.5, Readings: 5, ReadingsKnown: true}
	old := Session{ID: "old", Account: "a", Rate: 25, Busy: true, Movable: true, Started: now.Add(-2 * time.Hour)}
	fresh := Session{ID: "new", Account: "a", Rate: 15, Busy: true, Movable: true, Started: now.Add(-5 * time.Minute)}

	// Without the young lane the meter is 25: the mean with the readings' 5 is 15.
	g := GateYoung(Input{Now: now, Params: DefaultParams, Accounts: []Account{a}, Sessions: []Session{old, fresh}})
	if got := g.Accounts[0]; got.Rate != 25 || math.Abs(got.FarRate-15) > 0.01 {
		t.Fatalf("rate %.1f, far rate %.1f, want 25 and 15", got.Rate, got.FarRate)
	}

	// A session that ends in an hour is not also taken off after its end: 20 + 20 × 0.5 +
	// 14 × 0.5 = 37.
	b := a
	b.Rate, b.FarRate = 20, 14
	short := old
	short.Rate, short.Expected = 20, time.Hour
	if got := DefaultParams.Project(b, []Session{short}, 0, now).P5; math.Abs(got-37) > 0.1 {
		t.Fatalf("P5 %.1f, want 37", got)
	}

	// A destination's young lanes count in full to the reset, as without FarRate.
	src := Account{Key: "src", Label: "src", LoggedIn: true, W5: Window{Level: 90, Reset: now.Add(4 * time.Hour)}, W7: Window{Level: 10, Reset: now.Add(72 * time.Hour)}}
	dst := a
	dst.Rate, dst.Meter, dst.FarRate, dst.Readings = 4, 4, 2.5, 1
	young := fresh
	young.Rate = 0.001
	s := Session{ID: "s", Account: "src", Rate: 5, Busy: true, Movable: true, Started: now.Add(-2 * time.Hour)}
	// 20 + (4 × 0.5 + 2.5 × 3.5) + (14 + 5) × 4 = 107.
	in := GateYoung(Input{Now: now, Params: DefaultParams, LaneRate: 14, Accounts: []Account{src, dst}, Sessions: []Session{young, s}})
	if to, _ := Destination(in, "s"); to != "" {
		t.Fatalf("moved onto an account its young lane fills: %q", to)
	}
}
