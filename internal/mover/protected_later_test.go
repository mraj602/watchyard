package mover

import (
	"strings"
	"testing"
	"time"
)

// Live 2026-12-12 05:50: with the hit not near, an aggressive account that holds the session
// well past it (not to its own reset) is waited for rather than moving onto a protected one.
func TestAggressiveRoomBeforeProtected(t *testing.T) {
	now := time.Date(2026, 12, 12, 5, 50, 0, 0, time.UTC)
	acct := func(key string, level float64, reset time.Duration) Account {
		a := Account{Key: key, Label: key, LoggedIn: true, Ratio: 8, ReadAt: now,
			W5: Window{Level: level}, W7: Window{Level: 10, Reset: now.Add(100 * time.Hour)}}
		if reset > 0 {
			a.W5.Reset = now.Add(reset)
		}
		return a
	}
	p := DefaultParams
	s := Session{ID: "s", Account: "src", Rate: 24, Movable: true}
	kept := acct("kept", 2, 40*time.Minute) // protected, resetting soon: fits to it
	kept.Protected = true
	in := Input{Now: now, Params: p, Sessions: []Session{s},
		Accounts: []Account{acct("src", 40, 4*time.Hour), acct("cold", 4, 0), kept}}
	st := p.newMoveState(in)
	// The hit 2.5 hours off: wait for cold (3h30m at 24 points/h), not the protected one now.
	to, why := p.destination(in, s, st, map[string]float64{}, urgency{hit: 150 * time.Minute})
	if to != "" || !strings.Contains(why, "rather than onto a protected account") {
		t.Fatalf("soft: %q %q", to, why)
	}
	// A near hit: the protected one, which has room to its reset.
	if to, why = p.destination(in, s, st, map[string]float64{}, urgency{near: true, hit: 40 * time.Minute}); to != "kept" {
		t.Fatalf("near: %q %q", to, why)
	}
	// No aggressive account holds it past the hit: the protected one takes it.
	in.Accounts[1].W5 = Window{Level: 80, Reset: now.Add(4 * time.Hour)}
	if to, why = p.destination(in, s, st, map[string]float64{}, urgency{hit: 150 * time.Minute}); to != "kept" {
		t.Fatalf("no aggressive room: %q %q", to, why)
	}
}
