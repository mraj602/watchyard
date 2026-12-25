package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/mraj602/watchyard/internal/hub/hublock"
)

func TestNoMigrationUnderARunningHub(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "hub.db")
	old := LatestVersion() - 1
	oldHub(t, path, old)
	lock, err := hublock.Acquire(dir) // the older hub
	if err != nil {
		t.Fatal(err)
	}
	if s, err := Open(ctx, path, Options{NotUnderRunningHub: true}); err == nil {
		s.Close()
		t.Fatal("opened and migrated under a running hub")
	}
	if got := versionOfFile(t, path); got != old {
		t.Fatalf("schema v%d, want v%d untouched", got, old)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(ctx, path, Options{NotUnderRunningHub: true})
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
}
