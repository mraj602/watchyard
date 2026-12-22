package mover

import (
	"testing"
	"time"
)

// A lane leased without a session id counts once: when a session that no lease names started
// on its account since, it is that lane, already counted as a young one.
func TestUnnamedGrantCountsOnce(t *testing.T) {
	p := DefaultParams
	at := t0.Add(-3 * time.Minute)
	in := Input{Now: t0, Params: p, LaneRate: 8, Granted: []Grant{{Account: "a", At: at}}}
	sum := func(in Input) float64 {
		n := 0.0
		for _, s := range p.unseen(in)["a"] {
			n += s.Rate
		}
		return n
	}
	if got := sum(in); got != 8 {
		t.Fatalf("not started: %.0f, want 8", got)
	}
	s := Session{ID: "s", Account: "a", Started: at.Add(10 * time.Second)}
	in.Sessions = []Session{s}
	if got := sum(in); got != 0 {
		t.Fatalf("started: %.0f, want 0", got)
	}
	// One session answers for one lease.
	in.Granted = append(in.Granted, Grant{Account: "a", At: at})
	if got := sum(in); got != 8 {
		t.Fatalf("two leases, one session: %.0f, want 8", got)
	}
	// An older session, one on another account and one with its own lease do not.
	old, other, named := s, s, s
	old.ID, old.Started = "old", at.Add(-time.Minute)
	other.ID, other.Account = "other", "b"
	named.ID = "named"
	in.Sessions = []Session{old, other, named}
	in.Granted = []Grant{{Account: "a", At: at}, {Session: "named", Account: "a", At: at}}
	if got := sum(in); got != 8 {
		t.Fatalf("no session of its own: %.0f, want 8", got)
	}
}
