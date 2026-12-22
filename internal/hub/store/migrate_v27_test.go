package store

import (
	"context"
	"path/filepath"
	"testing"
)

// A v26 hub opens with this build and applies only 0027: its token rows stay, and the
// analytics covering index is there, in the column order the scans read.
func TestMigrateFromV26AnalyticsIndex(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hub.db")
	seedAt(t, 26, path,
		`INSERT INTO token_row (key, session_id, ts, model, input, output, cache_read, record_id) VALUES ('k1', 's1', 10, 'claude-sonnet-5', 5, 6, 7, 'r')`,
	)
	s, err := Open(ctx, path, Options{NoBackupBeforeMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v, _ := s.SchemaVersion(ctx); v != LatestVersion() || v < 27 {
		t.Fatalf("version %d", v)
	}
	var n int
	if err := s.R().QueryRow(`SELECT count(*) FROM token_row WHERE key = 'k1' AND input = 5 AND output = 6 AND cache_read = 7`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("token row after 0027: %v %d", err, n)
	}
	if err := s.R().QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'token_row_analytics'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("token_row_analytics: %v %d", err, n)
	}
	rows, err := s.R().Query(`SELECT name FROM pragma_index_info('token_row_analytics') ORDER BY seqno`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{"ts", "seat_id", "model", "session_id", "project", "input", "output", "cache_5m", "cache_1h", "cache_read"}
	if len(cols) != len(want) {
		t.Fatalf("index columns %v", cols)
	}
	for i, name := range want {
		if cols[i] != name {
			t.Fatalf("index columns %v", cols)
		}
	}
}
