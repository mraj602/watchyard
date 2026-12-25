package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

// A migration that fails half way (here: a table the last one wants to make is already
// there; on a real hub a full disk) leaves the database as it was, so the hub that ran
// before the upgrade can still start, and leaves no second copy of it behind.
func TestFailedUpgradeLeavesTheOldSchema(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "hub.db")
	const old = 21
	oldHub(t, path, old)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE token_rollup (x)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	for range 2 { // and again, as a service manager restarting it would
		s, err := Open(ctx, path, Options{})
		if err == nil {
			s.Close()
			t.Fatal("the migration did not fail")
		}
		if got := versionOfFile(t, path); got != old {
			t.Fatalf("schema v%d after a failed upgrade, want v%d", got, old)
		}
	}
	if copies, _ := filepath.Glob(path + ".pre-v*"); len(copies) != 0 {
		t.Fatalf("copies left by failed upgrades: %v", copies)
	}
}
