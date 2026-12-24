package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestVersion(t *testing.T) {
	var out, errb bytes.Buffer
	if code := dispatch([]string{"version"}, &out, &errb); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
	if !strings.HasPrefix(out.String(), "wy ") {
		t.Fatalf("unexpected output %q", out.String())
	}
	out.Reset()
	if code := dispatch([]string{"version", "-short"}, &out, &errb); code != 0 || strings.TrimSpace(out.String()) == "" {
		t.Fatalf("short: exit %d, out %q", code, out.String())
	}
}

func TestUnknownCommand(t *testing.T) {
	var out, errb bytes.Buffer
	if code := dispatch([]string{"nope"}, &out, &errb); code != 2 {
		t.Fatalf("want exit 2, got %d", code)
	}
}

func TestNoArgs(t *testing.T) {
	var out, errb bytes.Buffer
	if code := dispatch(nil, &out, &errb); code != 2 || !strings.Contains(errb.String(), "Usage") {
		t.Fatalf("want usage and exit 2, got %d %q", code, errb.String())
	}
}

// `wy hook` must never fail a Claude Code session, even with empty stdin.
func TestHookExitsZero(t *testing.T) {
	t.Setenv("WY_HOME", t.TempDir())
	var out, errb bytes.Buffer
	if code := dispatch([]string{"hook", "Stop"}, &out, &errb); code != 0 {
		t.Fatalf("hook must exit 0, got %d", code)
	}
}

// Asking a command with subcommands for help is not an unknown subcommand.
func TestSubcommandHelp(t *testing.T) {
	t.Setenv("WY_HOME", t.TempDir())
	for _, cmd := range []string{"account", "outbox", "direct-push"} {
		for _, arg := range []string{"--help", "-h", "help"} {
			var out, errb bytes.Buffer
			if code := dispatch([]string{cmd, arg}, &out, &errb); code != 0 || !strings.Contains(out.String(), "usage") {
				t.Errorf("%s %s: exit %d, stdout %q, stderr %q", cmd, arg, code, out.String(), errb.String())
			}
		}
	}
}
