package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// An Off account is named in one line: wy run goes on, account next --account does not lease it.
func TestOffAccountNote(t *testing.T) {
	f := newNextFixture(t)
	f.set("next.accounts.claude-2.mode", "off")
	var r nextRun
	dir := filepath.Join(f.home, ".claude-2")
	if n := offNote(f.env(&r), dir); !strings.HasPrefix(n, "claude-2 is Off") {
		t.Fatalf("note %q", n)
	}
	if n := offNote(f.env(&r), ""); n != "" {
		t.Fatalf("default folder: %q", n)
	}
	got := f.run("--no-hub", "--account", "claude-2")
	if got.code != exitNoAccount || !strings.Contains(got.errOut, "claude-2 cannot take it: off") || !strings.Contains(got.errOut, "still runs") || len(f.leaseFiles()) != 0 {
		t.Fatalf("%+v", got)
	}
}
