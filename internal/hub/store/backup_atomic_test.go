package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// While the copy is being written, and so whenever the process can be killed, nothing is at
// the backup's name.
func TestBackupNameOnlyWhenComplete(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	src, to := filepath.Join(dir, "hub.db"), filepath.Join(dir, "b.db")
	oldHub(t, src, LatestVersion())
	seen := false
	vacuumIntoStarted = func(part string) {
		seen = true
		if _, err := os.Stat(to); err == nil {
			t.Errorf("%s exists while the copy is written", to)
		}
		if part == to {
			t.Errorf("the copy is written straight to %s", to)
		}
	}
	defer func() { vacuumIntoStarted = nil }()
	if err := BackupFile(ctx, src, to); err != nil {
		t.Fatal(err)
	}
	if !seen || versionOfFile(t, to) != LatestVersion() {
		t.Fatalf("seen=%v", seen)
	}
	if left, _ := filepath.Glob(to + ".*"); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
	if err := BackupFile(ctx, src, to); err == nil {
		t.Fatal("overwrote an existing backup")
	}
}
