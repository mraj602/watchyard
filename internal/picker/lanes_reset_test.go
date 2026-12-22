package picker

import (
	"strings"
	"testing"
)

// Near the end of a 5-hour window a draining account's ceiling rises to 100%; a lane that
// outlives the reset must still fit under the ordinary cap until then.
func TestLanesOutlivingLaneFitsUntilReset(t *testing.T) {
	mk := func(h5, resetMin float64, ex []LaneExpect) LaneRow {
		s := world(99.5, 99.5)
		s["claude-2"] = LaneSample{TS: hrs(-1.0 / 60), Weekly: fp(40), FiveHour: fp(h5),
			FiveHourReset: hrs(resetMin / 60), WeeklyReset: hrs(12)}
		in := laneIn(s, 1)
		in.Params, in.Stats, in.Expects = DefaultLaneParams, LaneStats{Rate: 16, NRate: 20}, ex
		return rowOf(rank(t, in), "claude-2")
	}
	// 97.5% with 4 minutes left, a 48-minute lane: 98.6% at the reset, over 98.
	if row := mk(97.5, 4, nil); !row.Skip || !strings.Contains(row.Reason, "outlives the reset") {
		t.Fatalf("98%% near the reset: %+v", row)
	}
	// The same lane with room until the reset, and one with no reset near, are placed.
	if row := mk(80, 4, nil); row.Skip {
		t.Fatalf("80%%: %+v", row)
	}
	// A short lane that ends before the reset keeps the raised ceiling.
	if row := mk(92, 20, []LaneExpect{{Class: ExpectShort}}); strings.Contains(row.Reason, "outlives the reset") {
		t.Fatalf("short lane: %+v", row)
	}
}
