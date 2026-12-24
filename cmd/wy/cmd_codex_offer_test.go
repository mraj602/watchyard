package main

import (
	"strings"
	"testing"
)

// The offer of a real report (the fake codex) runs: --exec on the default account, whose
// label is "codex" and whose key is "default".
func TestAccountNextExecCodexDefaultAccount(t *testing.T) {
	jobTest(t)
	log := fakeCodex(t)
	wyRun("config", "set", "next.may_launch", "true")
	code, out, errs := wyRun("account", "next", "--no-hub", "--provider", "codex", "--exec", "--task-kind", "search", "--", "hi")
	if code != 0 || out != "the answer\n" {
		t.Fatalf("exec: %d %q %q", code, out, errs)
	}
	if l := readLog(t, log); !strings.Contains(l, "stdin:hi") {
		t.Fatalf("codex got %q", l)
	}
}
