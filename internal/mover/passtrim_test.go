package mover

import (
	"os"
	"testing"
	"time"
)

// Three days of passes can be far over the size at which the log is trimmed: it is rewritten
// only once its oldest line is well past three days, not at every pass.
func TestAppendPassTrimsSeldom(t *testing.T) {
	s := State{Dir: t.TempDir()}
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	big := make([]PassAccount, 400)
	for i := range big {
		big[i] = PassAccount{Key: "acct:0123456789abcdef/0123456789abcdef", Label: "claude"}
	}
	add := func(after time.Duration) os.FileInfo {
		t.Helper()
		if err := s.AppendPass(PassRecord{At: start.Add(after), Accounts: big}); err != nil {
			t.Fatal(err)
		}
		fi, err := os.Stat(s.path(passesFile))
		if err != nil {
			t.Fatal(err)
		}
		return fi
	}
	var first os.FileInfo
	for i := range 40 {
		fi := add(time.Duration(i) * time.Minute)
		if i == 0 {
			first = fi
		}
	}
	// Over the size, and every line inside three days plus the slack: appended to, not rewritten.
	if fi := add(passesKeep + passesSlack); fi.Size() < passesMaxSize || !os.SameFile(first, fi) {
		t.Fatalf("size %d, same file %v: want a large file that was only appended to", fi.Size(), os.SameFile(first, fi))
	}
	if n := len(s.Passes(time.Time{})); n != 41 {
		t.Fatalf("%d passes, want 41", n)
	}
	// The oldest line is past the slack: trimmed to the last three days.
	fi := add(passesKeep + passesSlack + time.Hour)
	if os.SameFile(first, fi) {
		t.Fatal("not trimmed")
	}
	got := s.Passes(time.Time{})
	if len(got) != 2 {
		t.Fatalf("%d passes after the trim, want the two recent ones", len(got))
	}
}

// A pass written while the clock was far ahead does not end the trimming once it is the
// oldest line left.
func TestAppendPassTrimsPastAFutureLine(t *testing.T) {
	s := State{Dir: t.TempDir()}
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	big := make([]PassAccount, 4000)
	for i := range big {
		big[i] = PassAccount{Key: "acct:0123456789abcdef/0123456789abcdef", Label: "claude"}
	}
	add := func(at time.Time) {
		t.Helper()
		if err := s.AppendPass(PassRecord{At: at, Accounts: big}); err != nil {
			t.Fatal(err)
		}
	}
	future := start.AddDate(3, 0, 0)
	add(future)
	for i := range 20 {
		add(start.Add(time.Duration(i) * 12 * time.Hour))
	}
	got := s.Passes(time.Time{})
	last := start.Add(19 * 12 * time.Hour)
	old := 0
	for _, p := range got {
		if p.At.Before(last.Add(-passesKeep - passesSlack - 12*time.Hour)) {
			old++
		}
	}
	if old > 0 {
		t.Fatalf("%d of %d passes are older than the trim allows", old, len(got))
	}
	if n := len(s.Passes(future)); n != 1 {
		t.Fatalf("%d future passes, want the one written", n)
	}
}
