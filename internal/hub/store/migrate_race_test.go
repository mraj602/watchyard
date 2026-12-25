package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// A hub that is stopped (SIGTERM cancels its context) during the migration leaves no copy:
// the database is as it was.
func TestStoppedUpgradeLeavesNoCopy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.db")
	old := LatestVersion() - 1
	oldHub(t, path, old)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s, err := Open(ctx, path, Options{Log: func(format string, _ ...any) {
		if strings.Contains(format, "before migrating") {
			cancel()
		}
	}})
	if err == nil {
		s.Close()
		t.Fatal("a cancelled migration succeeded")
	}
	if got := versionOfFile(t, path); got != old {
		t.Fatalf("schema v%d, want v%d", got, old)
	}
	if copies, _ := filepath.Glob(path + ".pre-v*"); len(copies) != 0 {
		t.Fatalf("copies left: %v", copies)
	}
}

// Another process migrated between this one's look at the schema and its write: there is
// nothing left to do, and that is not an error.
func TestMigratedByAnotherMeanwhile(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hub.db")
	oldHub(t, path, LatestVersion()-1)
	s, err := Open(ctx, path, Options{Log: func(format string, _ ...any) {
		if !strings.Contains(format, "before migrating") {
			return
		}
		other, err := Open(ctx, path, Options{NoBackupBeforeMigrate: true})
		if err != nil {
			t.Error(err)
			return
		}
		other.Close()
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v, err := s.SchemaVersion(ctx); err != nil || v != LatestVersion() {
		t.Fatalf("v%d, %v", v, err)
	}
	var owners int
	if err := s.R().QueryRow(`SELECT count(*) FROM owner`).Scan(&owners); err != nil || owners != 1 {
		t.Fatalf("%d owners, %v", owners, err)
	}
}
