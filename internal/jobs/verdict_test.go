package jobs

import "testing"

func TestEffectiveVerdictOfBench(t *testing.T) {
	pass := []VerdictEntry{{By: ByTest, Verdict: Pass}}
	if v := EffectiveVerdictOf(SourceBench, pass); v != Pass {
		t.Fatalf("bench test pass = %q", v)
	}
	if v := EffectiveVerdictOf(SourceLane, pass); v != Partial {
		t.Fatalf("lane test pass = %q", v)
	}
	if v := EffectiveVerdictOf(SourceBench, []VerdictEntry{{By: ByTest, Verdict: Fail}}); v != Fail {
		t.Fatalf("bench test fail = %q", v)
	}
	if v := EffectiveVerdictOf(SourceBench, []VerdictEntry{{By: ByTest, Verdict: Pass}, {By: "reviewer:x", Verdict: Partial}}); v != Partial {
		t.Fatalf("bench with partial reviewer = %q", v)
	}
}
