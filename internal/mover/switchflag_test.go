package mover

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSwitchAllowed(t *testing.T) {
	a, b, c := "acct:a/o1", "acct:b/o1", "acct:c/o2"
	for _, x := range []struct {
		mode, to string
		want     bool
	}{{"off", b, false}, {"same-org", b, true}, {"same-org", c, false}, {"any", c, true}, {"", c, false}} {
		if got := SwitchAllowed(x.mode, a, x.to); got != x.want {
			t.Errorf("SwitchAllowed(%q, %s) = %v", x.mode, x.to, got)
		}
	}
}

// The flag is added once, only to a print-mode resume that may switch: never kept from the old
// command line, never twice with a template that has it.
func TestSwitchFlagOnResume(t *testing.T) {
	l := Launch{SessionID: "s", Kind: KindHeadless, Argv: []string{"-p", SwitchFlag, "task"}}
	count := func(a []string) (n int) {
		for _, x := range a {
			if x == SwitchFlag {
				n++
			}
		}
		return n
	}
	if n := count(ResumeArgs(l, "note")); n != 0 {
		t.Fatalf("not allowed, %d flags", n)
	}
	l.AllowSwitch = true
	if n := count(ResumeArgs(l, "note")); n != 1 {
		t.Fatalf("allowed, %d flags", n)
	}
	got := Command("/bin/launch "+SwitchFlag, Target{Dir: "/x/.claude-2"}, ResumeArgs(l, "note"))
	if count(got) != 1 {
		t.Fatalf("template has it: %q", got)
	}
	l.Kind = KindTmux
	if slices.Contains(ResumeArgs(l, "note"), SwitchFlag) {
		t.Fatal("print-mode only")
	}
	h := &fakeHost{noSwitch: true}
	l.Kind, l.PID = KindHeadless, 100
	argv, err := Execute(h, l, Target{Dir: "/x/.claude-2"}, "", "note", filepath.Join(t.TempDir(), "log"))
	if err != nil || slices.Contains(argv, SwitchFlag) {
		t.Fatalf("an older claude: %q %v", argv, err)
	}
}

// Each claude version is asked for its flags once.
func TestKnowsFlagAskedOncePerVersion(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	asked, fail := 0, true
	defer func(f func(string) ([]byte, error)) { helpOf = f }(helpOf)
	helpOf = func(string) ([]byte, error) {
		asked++
		if fail {
			return nil, errors.New("no")
		}
		return []byte("  " + SwitchFlag + "  ...\n"), nil
	}
	st := NewState(t.TempDir())
	if knowsFlag(st, bin, SwitchFlag) {
		t.Fatal("unasked")
	}
	fail = false
	if !knowsFlag(st, bin, SwitchFlag) || !knowsFlag(st, bin, SwitchFlag) || asked != 2 {
		t.Fatalf("asked %d times", asked)
	}
	if err := os.WriteFile(bin, []byte(strings.Repeat("x", 30)), 0o700); err != nil {
		t.Fatal(err)
	}
	if !knowsFlag(st, bin, SwitchFlag) || asked != 3 {
		t.Fatalf("new version: asked %d times", asked)
	}
}

// Two accounts whose organisation is not known are not of the same one.
func TestSwitchAllowedUnknownOrg(t *testing.T) {
	if SwitchAllowed(SwitchSameOrg, "acct:a/", "acct:b/") || SwitchAllowed(SwitchSameOrg, "a", "b") {
		t.Fatal("an unknown organisation was taken as the same one")
	}
}
