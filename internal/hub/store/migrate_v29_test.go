package store

import (
	"context"
	"path/filepath"
	"testing"
)

// A v28 hub opens with this build and applies 0029: its session lists wait for the backfill,
// also one that a hub still running the older build stores after the migration. A hub that is
// new has nothing to wait for.
func TestMigrateFromV28SessionListed(t *testing.T) {
	ctx := context.Background()
	listed := func(s *Store) (rows int, done bool) {
		t.Helper()
		if err := s.R().QueryRow(`SELECT (SELECT count(*) FROM session_listed), done FROM session_listed_state`).Scan(&rows, &done); err != nil {
			t.Fatal(err)
		}
		return rows, done
	}
	insert := func(id string) string {
		return `INSERT INTO record (id, device_id, machine_id, kind, v, ts, received_at, slot, body)
			VALUES ('` + id + `', 'dev_1', 'm_1', 'session_list', 1, 10, 10, '~/.claude', '{}')`
	}
	path := filepath.Join(t.TempDir(), "hub.db")
	seedAt(t, 28, path,
		`INSERT OR IGNORE INTO owner (id, created_at) VALUES ('owner', 0)`,
		`INSERT INTO machine (id, name, first_seen) VALUES ('m_1', 'laptop', 1)`,
		`INSERT INTO device (id, kind, name, machine_id, token_hash, token_hint, scopes, created_at, created_by) VALUES ('dev_1', 'machine', 'laptop', 'm_1', zeroblob(32), '', '["write"]', 1, 'cli')`,
		insert("r_1"))
	s, err := Open(ctx, path, Options{NoBackupBeforeMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v, _ := s.SchemaVersion(ctx); v != LatestVersion() || v < 29 {
		t.Fatalf("version %d", v)
	}
	if n, done := listed(s); n != 0 || done {
		t.Fatalf("after the migration: %d rows, done %v", n, done)
	}
	if err := s.Write(ctx, func(tx *Tx) error { _, err := tx.exec(insert("r_0")); return err }); err != nil {
		t.Fatal(err)
	}
	parse := func([]byte) (bool, []ListedItem, bool) { return true, []ListedItem{{SessionID: "s1"}}, true }
	for done := false; !done; {
		if done, err = s.ListedStep(ctx, 1, parse); err != nil {
			t.Fatal(err)
		}
	}
	if n, done := listed(s); n != 4 || !done { // each list: complete, and one session
		t.Fatalf("after the backfill: %d rows, done %v", n, done)
	}

	fresh, err := Open(ctx, filepath.Join(t.TempDir(), "hub.db"), Options{NoBackupBeforeMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	if n, done := listed(fresh); n != 0 || !done {
		t.Fatalf("a new hub: %d rows, done %v", n, done)
	}
}
