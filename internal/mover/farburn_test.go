package mover

import (
	"math"
	"testing"
	"time"
)

// A meter over twice the readings' slope holds for FarBurnAfter; past it the account is
// projected at FarRate.
func TestProjectFarBurn(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	p := Params{Cap5: 90, Cap7: 90, WeekSpan: 24 * time.Hour, MinBurn: -1}
	a := Account{Key: "a", W5: Window{Level: 20, Reset: now.Add(3 * time.Hour)}, W7: Window{Level: 10, Reset: now.Add(72 * time.Hour)},
		Ratio: 8, Rate: 40}
	meter := p.Project(a, nil, 0, now)
	a.FarRate = 25
	far := p.Project(a, nil, 0, now)
	if math.Abs(meter.P5-140) > 0.1 || math.Abs(far.P5-(20+40*0.5+25*2.5)) > 0.1 {
		t.Fatalf("P5 %.1f then %.1f", meter.P5, far.P5)
	}
	// 80 points of room: 20 in the first half hour, 60 at 25 an hour.
	if meter.Hit != 2*time.Hour || far.Hit != 2*time.Hour+54*time.Minute {
		t.Fatalf("hit %v then %v", meter.Hit, far.Hit)
	}
	// Burn planned onto the account counts in full.
	if got := p.Project(a, nil, 10, now).P5 - far.P5; math.Abs(got-30) > 0.1 {
		t.Fatalf("10 points/h more adds %.1f", got)
	}
}
