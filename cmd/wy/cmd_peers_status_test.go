package main

import "testing"

// wy peers status shows one line per message with its outcome: the final status of a message
// to another machine names no session, and may be logged before the "queued" line.
func TestByMessage(t *testing.T) {
	queued := func(msg string) localAuditLine {
		return localAuditLine{TS: "q", Msg: msg, From: "a", To: "b", Size: 3, Status: "queued"}
	}
	final := func(msg, status string) localAuditLine { return localAuditLine{TS: "f", Msg: msg, Status: status} }
	got := byMessage([]localAuditLine{ // newest first
		final("m1", "delivered"), queued("m1"),
		queued("m2"), final("m2", "expired"),
		queued("m3"),
		{Status: "resumed"}, {Status: "resumed"},
	})
	want := []string{"m1 a delivered f", "m2 a expired f", "m3 a queued q", "  resumed ", "  resumed "}
	if len(got) != len(want) {
		t.Fatalf("lines: %+v", got)
	}
	for i, l := range got {
		if s := l.Msg + " " + l.From + " " + l.Status + " " + l.TS; s != want[i] {
			t.Errorf("%d: %q, want %q", i, s, want[i])
		}
	}
}
