package grok

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/grokpeer"
	"github.com/mraj602/watchyard/internal/provider"
)

func countingGrok(t *testing.T) (bin, log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "calls.log")
	bin = filepath.Join(dir, "grok")
	body := "#!/bin/sh\necho \"$*\" >> " + log + "\ncase \"$1\" in\n--version) echo 'grok 4.7.1' ;;\nusage) echo '{\"sessionId\":\"x\",\"session\":{\"totalTokens\":5}}' ;;\n*) exit 1 ;;\nesac\n"
	if err := os.WriteFile(bin, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, log
}

func calls(t *testing.T, log, prefix string) int {
	b, _ := os.ReadFile(log)
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, prefix) {
			n++
		}
	}
	return n
}

func TestDetectCachedPerProvider(t *testing.T) {
	bin, log := countingGrok(t)
	p := &Provider{Home: t.TempDir(), Bin: bin, State: t.TempDir()}
	for i := 0; i < 3; i++ {
		if _, ok := p.Detect(context.Background()); !ok {
			t.Fatal("detect failed")
		}
	}
	if n := calls(t, log, "--version"); n != 1 {
		t.Fatalf("--version ran %d times", n)
	}
}

func TestSessionsCapsUsageCalls(t *testing.T) {
	bin, log := countingGrok(t)
	state := t.TempDir()
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	h := &grokpeer.Host{State: state}
	for i := 0; i < 12; i++ {
		id := "s" + string(rune('a'+i))
		if err := h.Save(grokpeer.Record{ID: id, Dir: "/w", LastRun: now.Add(-time.Duration(i) * time.Hour), Turns: 1, Tokens: 5}); err != nil {
			t.Fatal(err)
		}
	}
	p := &Provider{Home: t.TempDir(), Bin: bin, State: state, Now: func() time.Time { return now }}
	ss, _ := p.Sessions(context.Background(), provider.Account{Key: "default"})
	if len(ss) != 12 {
		t.Fatalf("sessions %d", len(ss))
	}
	if n := calls(t, log, "usage"); n > maxSessionUsageCalls {
		t.Fatalf("usage ran %d times", n)
	}
}
