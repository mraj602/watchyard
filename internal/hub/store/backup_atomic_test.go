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

// A service that is killed while it copies and starts again does not fill the disk with
// partial copies. Complete copies and other files stay.
func TestMigrationRemovesPartialCopies(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hub.db")
	oldHub(t, path, LatestVersion()-1)
	partial := []string{path + ".pre-v28-20260101T000000Z.bak.part-1", path + ".pre-v28-20260101T000000Z.bak.part-1-journal"}
	keep := []string{path + ".pre-v28-20260101T000000Z.bak", filepath.Join(dir, "other.db.pre-v28-x.bak.part-1")}
	for _, p := range append(partial, keep...) {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(context.Background(), path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	for _, p := range partial {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s is still there", p)
		}
	}
	for _, p := range keep {
		if _, err := os.Stat(p); err != nil {
			t.Error(err)
		}
	}
}
