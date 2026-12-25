package mover

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// The cache answers as State does, and reads the log again when it changes.
func TestLogCacheFollowsTheLog(t *testing.T) {
	s := State{Dir: t.TempDir()}
	c := NewLogCache(s)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	since := now.Add(-24 * time.Hour)
	same := func(step string) {
		t.Helper()
		for _, id := range []string{"a", "a2", "b", "nobody"} {
			if got, want := c.PastSlots(id, since), s.PastSlots(id, since); !reflect.DeepEqual(got, want) {
				t.Errorf("%s: PastSlots(%s) = %v, State says %v", step, id, got, want)
			}
			if got, want := c.PastIDs(id, since), s.PastIDs(id, since); !reflect.DeepEqual(got, want) {
				t.Errorf("%s: PastIDs(%s) = %v, State says %v", step, id, got, want)
			}
		}
	}
	add := func(e LogEntry) {
		t.Helper()
		if err := s.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	same("no log yet")
	add(LogEntry{At: now.Add(-48 * time.Hour), SessionID: "a", FromDir: "/old", ToDir: "/one"})
	add(LogEntry{At: now.Add(-3 * time.Hour), SessionID: "a", FromDir: "/one", ToDir: "/two", ResumedAs: "a2"})
	add(LogEntry{At: now.Add(-2 * time.Hour), SessionID: "b", FromDir: "/one", ToDir: "/two", Error: "failed"})
	same("first moves")
	if got := c.PastSlots("a2", since); !reflect.DeepEqual(got, []string{"/one"}) {
		t.Fatalf("PastSlots(a2) = %v", got)
	}
	add(LogEntry{At: now.Add(-time.Hour), SessionID: "a2", FromDir: "/two", ToDir: "/three"})
	same("after an append")
	if got := c.PastSlots("a2", since); !reflect.DeepEqual(got, []string{"/two", "/one"}) {
		t.Fatalf("PastSlots(a2) after a second move = %v", got)
	}
	// A rewritten log (a new file moved over it) is another file.
	tmp := filepath.Join(s.Dir, "tmp")
	if err := os.WriteFile(tmp, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, s.path("moves.jsonl")); err != nil {
		t.Fatal(err)
	}
	same("after a rewrite")
	if err := os.Remove(s.path("moves.jsonl")); err != nil {
		t.Fatal(err)
	}
	same("after a removal")
}

// A read that fails for a moment (too many open files, say) is not remembered as an empty log.
func TestLogCacheTriesAFailedReadAgain(t *testing.T) {
	s := State{Dir: t.TempDir()}
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	add := func(from, to string) {
		t.Helper()
		at = at.Add(time.Minute)
		if err := s.Append(LogEntry{At: at, SessionID: "a", FromDir: from, ToDir: to}); err != nil {
			t.Fatal(err)
		}
	}
	mode := func(m os.FileMode) {
		t.Helper()
		if err := os.Chmod(s.path("moves.jsonl"), m); err != nil {
			t.Fatal(err)
		}
	}
	add("/one", "/two")
	mode(0)
	if f, err := os.Open(s.path("moves.jsonl")); err == nil {
		f.Close()
		t.Skip("this user reads a file of mode 0")
	}
	c := NewLogCache(s)
	if got := c.PastSlots("a", time.Time{}); got != nil {
		t.Fatalf("PastSlots of an unreadable log = %v", got)
	}
	mode(0o600)
	if got := c.PastSlots("a", time.Time{}); !reflect.DeepEqual(got, []string{"/one"}) {
		t.Fatalf("PastSlots once it can be read = %v", got)
	}
	// Once read, the log is still known while its new lines cannot be read.
	add("/two", "/three")
	mode(0)
	if got := c.PastSlots("a", time.Time{}); !reflect.DeepEqual(got, []string{"/one"}) {
		t.Fatalf("PastSlots during a later failure = %v", got)
	}
	mode(0o600)
	if got := c.PastSlots("a", time.Time{}); !reflect.DeepEqual(got, []string{"/two", "/one"}) {
		t.Fatalf("PastSlots after it = %v", got)
	}
}
