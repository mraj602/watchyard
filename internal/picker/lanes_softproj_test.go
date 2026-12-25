package picker

import (
	"strings"
	"testing"
)

// An account that takes a lane only past a soft limit (NoStall) must still stay where the
// switch would leave it: a full drain or a burst-capped account does not take lanes until it
// is projected far over its cap.
func TestLanesSoftPickKeepsSwitchProjection(t *testing.T) {
	mv := &MoverView{Cap5: 95, Cap7: 98, Cap5Protected: 80, Cap7Protected: 80, WeekSpanH: 5, Units: map[string]float64{},
		ExpectFloorH: 0.5, Hysteresis: 5, YoungMin: 15}
	s := world(99.5, 99.5)
	s["claude-2"] = smp(40, 20, 1, 72)
	mk := func(m *MoverView) (LaneResult, LaneRow) {
		in := laneIn(s, 12)
		in.Params = DefaultLaneParams
		in.Stats, in.Mover = LaneStats{Rate: 12, NRate: 20}, m
		r := rank(t, in)
		return r, rowOf(r, "claude-2")
	}
	free, _ := mk(nil)
	got, _ := mk(mv)
	if len(free.Picks) <= len(got.Picks) {
		t.Fatalf("switch off %d picks, on %d: the projection bounds nothing", len(free.Picks), len(got.Picks))
	}
	// 20 points, each 48-minute lane adding 9.6 before the cap 95 less 5: 7 lanes, not 12.
	if len(got.Picks) != 7 || got.Waiting != 5 {
		t.Fatalf("picks %d waiting %d: %+v", len(got.Picks), got.Waiting, got.Picks)
	}
	in := laneIn(s, 1)
	in.Params, in.Stats, in.Mover = DefaultLaneParams, LaneStats{Rate: 12, NRate: 20}, mv
	for range 7 {
		in.Leases = append(in.Leases, LaneLease{Key: "claude-2", T0: hrs(-1.0 / 60), Launched: true})
	}
	if row := rowOf(rank(t, in), "claude-2"); !row.Skip || !strings.Contains(row.Reason, "switch's projection") {
		t.Fatalf("with one lane just leased: %+v", row)
	}
}
