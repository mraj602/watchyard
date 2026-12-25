package peers

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func auditEnv(t *testing.T) (Env, func(path, text string, mtime time.Time)) {
	t.Helper()
	e := Env{State: t.TempDir()}
	if err := os.MkdirAll(filepath.Dir(e.AuditPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	return e, func(path, text string, mtime time.Time) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
}

func auditText(at time.Time) string {
	return fmt.Sprintf(`{"ts":%q,"msg":"m","status":"delivered"}`+"\n", at.Format(time.RFC3339Nano))
}

func gone(path string) bool {
	_, err := os.Stat(path)
	return os.IsNotExist(err)
}

// A machine that stopped messaging keeps neither file for ever.
func TestRotateAuditDeletesTheOldLogOfAQuietMachine(t *testing.T) {
	e, write := auditEnv(t)
	now := time.Now()
	last := now.Add(-20 * 24 * time.Hour)
	write(e.AuditPath(), auditText(now.Add(-31*24*time.Hour))+auditText(last), last)
	if err := e.RotateAudit(now); err != nil {
		t.Fatal(err)
	}
	if gone(e.OldAuditPath()) {
		t.Fatal("a line 20 days old is gone")
	}
	if err := e.RotateAudit(now.Add(11 * 24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if !gone(e.OldAuditPath()) || !gone(e.AuditPath()) {
		t.Error("lines over 30 days old are kept although nothing is written any more")
	}
}

// A torn first line does not stop the rotation.
func TestRotateAuditSkipsATornFirstLine(t *testing.T) {
	e, write := auditEnv(t)
	now := time.Now()
	write(e.AuditPath(), `{"ts":"2026-`+"\n"+auditText(now.Add(-31*24*time.Hour))+auditText(now), now)
	if err := e.RotateAudit(now); err != nil {
		t.Fatal(err)
	}
	if gone(e.OldAuditPath()) {
		t.Error("not rotated")
	}
}
