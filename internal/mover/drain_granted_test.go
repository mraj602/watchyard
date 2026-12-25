package mover

import (
	"testing"
	"time"
)

// A drain pull counts what was already granted to the account: lanes just leased there, not
// burning yet, use up the room a pull would have taken.
func TestDrainPullCountsGrantedLanes(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	acct := func(key string) Account {
		return Account{Key: key, Label: key, LoggedIn: true, W5: Window{Level: 40, Reset: now.Add(2 * time.Hour)},
			W7: Window{Level: 30, Reset: now.Add(48 * time.Hour)}}
	}
	d := acct("d")
	d.DrainUntil = now.Add(10 * time.Hour)
	in := Input{Now: now, Params: DefaultParams, LaneRate: 10, Accounts: []Account{d, acct("src")},
		Sessions: []Session{{ID: "s", Account: "src", Rate: 10, Movable: true, Busy: true}}}
	if r := Plan(in); len(r.Moves) != 1 || r.Moves[0].To != "d" {
		t.Fatalf("no pull: %+v", r.Moves)
	}
	in.Granted = []Grant{{Session: "a", Account: "d", At: now}, {Session: "b", Account: "d", At: now}}
	if r := Plan(in); len(r.Moves) != 0 {
		t.Fatalf("pulled past the granted lanes: %+v", r.Moves)
	}
}
