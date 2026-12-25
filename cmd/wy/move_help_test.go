package main

import (
	"bytes"
	"strings"
	"testing"
)

// setup.md 8.6: interactive sessions are moved exactly like agents. The help must not
// promise a session in a terminal or tmux pane that it stays.
func TestMoveHelpSaysInteractiveSessionsMove(t *testing.T) {
	var b bytes.Buffer
	moveUsage(&b)
	help := strings.Join(strings.Fields(b.String()), " ")
	if strings.Contains(help, "never restarted") || !strings.Contains(help, "Sessions you work in are moved too") {
		t.Fatalf("wy move help on interactive sessions:\n%s", b.String())
	}
}
