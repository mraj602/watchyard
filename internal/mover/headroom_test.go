package mover

import (
	"testing"
	"time"
)

// Burn on its way to a destination (a session still restarting after its move, a lane just
// leased) counts there, and a destination with a real margin goes before one that only fits.
func TestDestinationCountsUnseenBurnAndPrefersMargin(t *testing.T) {
	now := time.Date(2026, 12, 13, 17, 52, 0, 0, time.UTC)
	reset := now.Add(2 * time.Hour)
	acct := func(key string, level float64) Account {
		return Account{Key: key, Label: key, LoggedIn: true, W5: Window{Level: level, Reset: reset}, W7: Window{Level: 10, Reset: now.Add(48 * time.Hour)}}
	}
	s := Session{ID: "s", Account: "src", Rate: 8, Movable: true, Busy: true}
	in := Input{Now: now, Params: DefaultParams, LaneRate: 8, Sessions: []Session{s},
		Accounts: []Account{acct("src", 90), acct("a", 45), acct("b", 55)}}
	to := func(in Input) string { k, _ := Destination(in, "s"); return k }
	// Equal comfort: the picker's order.
	if got := to(in); got != "a" {
		t.Fatalf("to %q, want a", got)
	}
	// A move into a 2 minutes ago, its session not listed yet: a would end at 93%.
	moved := in
	moved.Recent = []Record{{Session: "gone", From: "src", To: "a", At: now.Add(-2 * time.Minute), Rate: 16, RateKnown: true}}
	if got := to(moved); got != "b" {
		t.Fatalf("with a move on its way: to %q, want b", got)
	}
	// The same for lanes just leased on a.
	granted := in
	granted.Granted = []Grant{{Session: "l1", Account: "a", At: now.Add(-time.Minute)}, {Account: "a", At: now}}
	if got := to(granted); got != "b" {
		t.Fatalf("with lanes just leased: to %q, want b", got)
	}
	// a fits (81%) but only just; b keeps a real margin.
	tight := in
	tight.Accounts = []Account{acct("src", 90), acct("a", 65), acct("b", 50)}
	if got := to(tight); got != "b" {
		t.Fatalf("a tight fit: to %q, want b", got)
	}
}
