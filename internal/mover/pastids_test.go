package mover

import (
	"strings"
	"testing"
	"time"
)

func TestPastIDs(t *testing.T) {
	st := NewState(t.TempDir())
	at := time.Now()
	for _, e := range []LogEntry{
		{At: at, SessionID: "a", ResumedAs: "b"},
		{At: at, SessionID: "b"},
		{At: at, SessionID: "b", ResumedAs: "c"},
		{At: at, SessionID: "x", ResumedAs: "y"},
	} {
		if err := st.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(st.PastIDs("c", at.Add(-time.Hour)), ","); got != "b,a" {
		t.Fatalf("c: %q", got)
	}
	if got := st.PastIDs("a", at.Add(-time.Hour)); got != nil {
		t.Fatalf("a: %v", got)
	}
}
