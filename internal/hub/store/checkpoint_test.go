package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// A busy reader does not make Prune, or the Close of another process, hold the writer for
// the busy timeout while they try to truncate the WAL.
func TestWALTruncateDoesNotWaitForReaders(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hub.db")
	s, err := Open(ctx, path, Options{NoBackupBeforeMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	other, err := Open(ctx, path, Options{NoBackupBeforeMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	read, err := s.r.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer read.Rollback()
	var n int
	if err := read.QueryRowContext(ctx, `SELECT count(*) FROM owner`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	write := func(s *Store) {
		if err := s.Write(ctx, func(tx *Tx) error {
			_, err := tx.exec(`UPDATE owner SET created_at = created_at + 1`)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	write(s) // the reader's snapshot is now behind: the WAL cannot be truncated

	start := time.Now()
	if _, err := s.Prune(ctx, time.Now(), false); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("Prune took %s beside a reader", d)
	}
	write(other)
	start = time.Now()
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("Close took %s beside a reader", d)
	}
	// The writer's own busy timeout is back: it still waits for another writer.
	var ms int
	if err := s.w.QueryRowContext(ctx, `PRAGMA busy_timeout`).Scan(&ms); err != nil || ms != 10000 {
		t.Errorf("busy_timeout after the checkpoint: %d %v", ms, err)
	}
}
