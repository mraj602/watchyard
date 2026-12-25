package store

import (
	"context"
	"database/sql"
	"testing"
)

// oldHub writes a database as a hub of schema version v left it.
func oldHub(t *testing.T, path string, v int) {
	t.Helper()
	ms, err := Migrations()
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, m := range ms[:v] {
		if _, err := db.Exec(m.SQL); err != nil {
			t.Fatalf("%s: %v", m.Name, err)
		}
		if _, err := db.Exec(`INSERT OR REPLACE INTO schema_version (version, applied_at, wy_version) VALUES (?, 1000, 'old')`, m.Version); err != nil {
			t.Fatal(err)
		}
	}
}

func versionOfFile(t *testing.T, path string) int {
	t.Helper()
	v, err := ReadSchemaVersion(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
