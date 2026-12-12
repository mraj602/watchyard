package mover

import (
	"strings"
	"testing"
	"time"
)

// A short meter spike right after a refill projects 200-400% over the whole window, so a
// 5-hour trigger whose hit is far off must hold FarHold before it moves anything (live
// 2026-12-12: claude-3 "397%" at 04:37, claude-4 "222%" at 08:31, both bursts over within
// minutes). A sustained burn that the readings agree with still moves.
func TestFarHold(t *testing.T) {
	now := time.Date(2026, 12, 12, 8, 31, 47, 0, time.UTC)
	cases := []struct {
		name     string
		level    float64
		rate     float64
		readings float64 // < 0: no readings
		held     time.Duration
		streak   int
		move     bool
	}{
		// 08:31:47 claude-4: l5 1, r5 44.6, readings ~0, second pass of the spike.
		{"claude-4 spike after refill", 1, 44.6, 1, 90 * time.Second, 2, false},
		// 04:37:59 claude-3: l5 8, r5 80.9, readings ~10 points/h, 7.5 minutes in.
		{"claude-3 meter spike, readings low", 8, 80.9, 10, 450 * time.Second, 8, false},
		// The same meter spike, 12 minutes in: the readings still disagree, so it waits 20.
		{"meter over twice the readings waits twice as long", 8, 80.9, 10, 12 * time.Minute, 12, false},
		{"meter over twice the readings, 20 minutes in", 8, 80.9, 10, 20 * time.Minute, 20, true},
		// 40/h held for 15 minutes with readings agreeing: a real burn.
		{"sustained burn, readings agree", 1, 40, 38, 15 * time.Minute, 15, true},
		{"sustained burn, no readings yet", 1, 40, -1, 15 * time.Minute, 15, true},
		{"sustained burn, not yet 10 minutes", 1, 40, 38, 9 * time.Minute, 9, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := DefaultParams
			src := Account{Key: "acct:a/o", Label: "src", Rate: c.rate, Meter: c.rate, LoggedIn: true, Ratio: 7.2,
				Readings: c.readings, ReadingsKnown: c.readings >= 0,
				W5: Window{Level: c.level, Reset: now.Add(5*time.Hour - 90*time.Second)}, W7: Window{Level: 20, Reset: now.Add(100 * time.Hour)}}
			dst := Account{Key: "acct:b/o", Label: "dst", LoggedIn: true, Ratio: 7.2,
				W5: Window{Level: 0, Reset: now.Add(5 * time.Hour)}, W7: Window{Level: 10, Reset: now.Add(72 * time.Hour)}}
			s := Session{ID: "s1", Account: src.Key, Rate: c.rate, Busy: true, Movable: true, Started: now.Add(-time.Hour)}
			k := src.Key + " " + Win5h
			in := Input{Now: now, Params: p, Accounts: []Account{src, dst}, Sessions: []Session{s},
				Streak: map[string]int{k: c.streak - 1}, StreakSince: map[string]time.Time{k: now.Add(-c.held)}}
			r := Plan(in)
			got := len(r.Moves) > 0
			if got != c.move {
				t.Fatalf("moved %v, want %v: moves %+v skips %+v", got, c.move, r.Moves, r.Skips)
			}
			if !c.move && len(r.Skips) == 0 {
				t.Fatal("held without a skip that says why")
			}
		})
	}
}

// The streak's start is kept across passes; a near hit skips the hold, and 0 turns it off.
func TestFarHoldStartAndNear(t *testing.T) {
	now := time.Date(2026, 12, 12, 8, 31, 47, 0, time.UTC)
	p := DefaultParams
	dst := Account{Key: "acct:b/o", Label: "dst", LoggedIn: true, Ratio: 7.2,
		W5: Window{Level: 0, Reset: now.Add(5 * time.Hour)}, W7: Window{Level: 10, Reset: now.Add(72 * time.Hour)}}
	src := Account{Key: "acct:a/o", Label: "src", Rate: 44.6, Meter: 44.6, LoggedIn: true, Ratio: 7.2,
		W5: Window{Level: 1, Reset: now.Add(5 * time.Hour)}, W7: Window{Level: 20, Reset: now.Add(100 * time.Hour)}}
	sess := Session{ID: "s1", Account: src.Key, Rate: 44.6, Busy: true, Movable: true, Started: now.Add(-time.Hour)}
	in := Input{Now: now, Params: p, Accounts: []Account{src, dst}, Sessions: []Session{sess}}
	k := src.Key + " " + Win5h
	r := Plan(in)
	if !r.StreakSince[k].Equal(now) || r.Streak[k] != 1 {
		t.Fatalf("first pass: streak %v since %v", r.Streak, r.StreakSince)
	}
	in.Streak, in.StreakSince, in.Now = r.Streak, r.StreakSince, now.Add(time.Minute)
	if r2 := Plan(in); !r2.StreakSince[k].Equal(now) || r2.Streak[k] != 2 || len(r2.Moves) != 0 {
		t.Fatalf("second pass: streak %v since %v moves %v", r2.Streak, r2.StreakSince, r2.Moves)
	}
	// FarHold 0: the old filter, two passes.
	in.Params.FarHold = 0
	if r := Plan(in); len(r.Moves) == 0 {
		t.Fatalf("far hold 0 still held: %+v", r.Skips)
	}
	// A hit within SpikeNear acts on the second pass, hold or not.
	near := src
	near.W5.Level, near.Rate, near.Meter = 80, 60, 60 // 100% in 20 min
	sess.Rate = 60
	in = Input{Now: now, Params: p, Accounts: []Account{near, dst}, Sessions: []Session{sess},
		Streak: map[string]int{k: 1}, StreakSince: map[string]time.Time{k: now.Add(-time.Minute)}}
	if r := Plan(in); len(r.Moves) == 0 {
		t.Fatalf("a near hit waited: %+v", r.Skips)
	}
}

// The move reason names the account burn that drove the trigger, then the session's own.
func TestReasonAccountBurn(t *testing.T) {
	now := time.Date(2026, 12, 12, 8, 31, 47, 0, time.UTC)
	a := Account{Key: "acct:a/o", Label: "src"}
	p := DefaultParams
	got := p.reason(a, Move{Window: Win5h, P: 222, Rate: 18, AccountRate: 44.6}, "", now)
	want := "5h projected 222% (cap 95%) at 44.6 points/h of account burn (this session 18.0)"
	if !strings.HasPrefix(got, want) {
		t.Fatalf("reason %q, want prefix %q", got, want)
	}
	if got := p.reason(a, Move{Window: Win5h, P: 120, Rate: 18, AccountRate: 18}, "", now); !strings.Contains(got, "18.0 points/h of burn") {
		t.Fatalf("reason %q", got)
	}
}
