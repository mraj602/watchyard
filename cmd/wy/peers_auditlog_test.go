package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	peerspkg "github.com/mraj602/watchyard/internal/peers"
)

// The newest lines of a long audit log are read, and a month-old log is set aside, not lost.
func TestLocalAuditLargeAndRotated(t *testing.T) {
	e := peerspkg.Env{State: t.TempDir()}
	if err := os.MkdirAll(filepath.Dir(e.AuditPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	line := func(msg string, at time.Time) string {
		return fmt.Sprintf(`{"ts":%q,"msg":%q,"status":"delivered","detail":%q}`+"\n",
			at.Format(time.RFC3339Nano), msg, strings.Repeat("x", 1000))
	}
	var b strings.Builder
	b.WriteString(line("first", now.Add(-31*24*time.Hour)))
	for b.Len() < 17<<20 {
		b.WriteString(line("middle", now.Add(-time.Hour)))
	}
	b.WriteString(line("newest", now))
	if err := os.WriteFile(e.AuditPath(), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	since := now.Add(-24 * time.Hour)
	if got := readLocalAudit(e, since); len(got) == 0 || got[0].Msg != "newest" {
		t.Fatalf("newest line not read: %d lines", len(got))
	}
	if err := e.RotateAudit(now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(e.AuditPath()); !os.IsNotExist(err) {
		t.Fatalf("not rotated: %v", err)
	}
	if err := os.WriteFile(e.AuditPath(), []byte(line("after", now)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.RotateAudit(now); err != nil {
		t.Fatal(err)
	}
	got := readLocalAudit(e, since)
	if len(got) < 3 || got[0].Msg != "after" || got[1].Msg != "newest" {
		t.Fatalf("after rotation: %d lines", len(got))
	}
}
