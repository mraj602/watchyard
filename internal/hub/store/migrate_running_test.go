package store

import (
	"context"
	"path/filepath"
	"strings"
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

// The lock is held for the whole migration, not only looked at: a hub that starts while a
// command migrates would run on into the new schema.
func TestNoHubStartsDuringACommandsMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "hub.db")
	oldHub(t, path, LatestVersion()-1)
	copied := false
	s, err := Open(ctx, path, Options{NotUnderRunningHub: true, Log: func(format string, _ ...any) {
		if !strings.Contains(format, "before migrating") {
			return
		}
		copied = true // between the copy and the migration
		if lock, err := hublock.Acquire(dir); err == nil {
			lock.Release()
			t.Error("a hub could start while a command migrates")
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !copied {
		t.Fatal("no copy was made")
	}
	if held, err := hublock.Held(dir); err != nil || held {
		t.Fatalf("after the migration: held=%v err=%v", held, err)
	}
}
