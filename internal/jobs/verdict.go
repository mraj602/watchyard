package jobs

import "strings"

// EffectiveVerdict folds a job's verdict entries (the latest per giver) into one:
//
//   - an owner entry wins outright (the owner's override);
//   - otherwise a fail from the test or from any reviewer is fail;
//   - test pass AND at least one reviewer pass (none failing) is pass;
//   - any other pass or partial from the test or a reviewer is partial;
//   - otherwise unknown.
//
// A "self" entry (the worker judging its own job) is kept but never counts.
func EffectiveVerdict(entries []VerdictEntry) string {
	var owner string
	var test string
	var revPass, revFail, revPartial bool
	for _, e := range entries {
		switch {
		case e.By == ByOwner:
			owner = e.Verdict
		case e.By == ByTest:
			test = e.Verdict
		case strings.HasPrefix(e.By, ReviewerBy):
			switch e.Verdict {
			case Pass:
				revPass = true
			case Fail:
				revFail = true
			case Partial:
				revPartial = true
			}
		}
	}
	if owner == Pass || owner == Fail {
		return owner
	}
	if test == Fail || revFail {
		return Fail
	}
	if test == Pass && revPass && !revPartial {
		return Pass
	}
	if test == Pass || test == Partial || revPass || revPartial {
		return Partial
	}
	return Unknown
}

// EffectiveVerdictOf is EffectiveVerdict for a whole record. A benchmark job (source
// bench) is judged by its task check alone, so a test pass is a pass there; lane jobs
// still need a reviewer as well.
func EffectiveVerdictOf(source string, entries []VerdictEntry) string {
	v := EffectiveVerdict(entries)
	if source == SourceBench && v == Partial {
		var test string
		var other bool
		for _, e := range entries {
			switch {
			case e.By == ByTest:
				test = e.Verdict
			case e.By == ByOwner || strings.HasPrefix(e.By, ReviewerBy):
				other = true
			}
		}
		if test == Pass && !other {
			return Pass
		}
	}
	return v
}
