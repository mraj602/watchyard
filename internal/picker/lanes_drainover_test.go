package picker

import "testing"

// An over pick (NoStall) on a draining account stops at the drain's aim, with the lanes already
// committed counted to the weekly reset; before the fix it ran on to the hard limit (98).
func TestDrainOverPickStopsAtAim(t *testing.T) {
	in := nsIn(map[string]LaneSample{aggrNames[0]: dsmp(94, 5, 20, 4)}, 1)
	placed := 0
	for ; placed < 100; placed++ {
		r := rank(t, in)
		if len(r.Picks) == 0 {
			break
		}
		d := rowOf(r, aggrNames[0]).Drain
		if !d.On {
			t.Fatalf("lane %d: not draining", placed)
		}
		// Committed before this lane: under the aim, or it would not have been placed.
		if d.Projected > d.AimNow {
			t.Fatalf("lane %d placed with the week projected %.1f, aim %.1f", placed, d.Projected, d.AimNow)
		}
		L := dlease(aggrNames[0], 1)
		L.EstRate = 12
		in.Leases = append(in.Leases, L)
	}
	d := rowOf(rank(t, in), aggrNames[0]).Drain
	if placed == 0 || placed == 100 {
		t.Fatalf("placed %d lanes: a drain under its aim takes lanes, then stops", placed)
	}
	t.Logf("placed %d, projected %.1f, aim %.1f", placed, d.Projected, d.AimNow)
}
