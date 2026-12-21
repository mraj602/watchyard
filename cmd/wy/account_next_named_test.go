package main

import (
	"strings"
	"testing"
)

// --account leases the named account or none, with its reason; --exclude leaves accounts out.
func TestAccountNextNamedAndExcluded(t *testing.T) {
	f := newNextFixture(t)
	free := f.run("--no-hub", "--no-reserve")
	if free.code != 0 {
		t.Fatalf("%+v", free)
	}
	first := strings.Fields(free.out)[0]
	other := "claude"
	if first == "claude" {
		other = "claude-2"
	}
	if r := f.run("--no-hub", "--account", other); r.code != 0 || strings.Fields(r.out)[0] != other {
		t.Fatalf("--account %s: %+v", other, r)
	}
	if r := f.run("--no-hub", "--no-reserve", "--exclude", first+",claude-3"); r.code != 0 || strings.Fields(r.out)[0] != other {
		t.Fatalf("--exclude %s: %+v", first, r)
	}
	// Both left out, a logged-out account, unknown names: exit 4 and why.
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--exclude", "claude", "--exclude", "claude-2"}, "No account can take"},
		{[]string{"--account", "claude-3"}, "claude-3 cannot take it: not logged in"},
		{[]string{"--account", "claude-9"}, "no such account"},
		{[]string{"--exclude", "claude-9"}, "no such account"},
		{[]string{"--account", "claude", "--exclude", "claude"}, "also left out"},
	} {
		if r := f.run(append([]string{"--no-hub"}, c.args...)...); r.code != exitNoAccount || !strings.Contains(r.out+r.errOut, c.want) {
			t.Fatalf("%v: %+v", c.args, r)
		}
	}
}
