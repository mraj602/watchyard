package storetest

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mraj602/watchyard/internal/hub/store"
)

// dump is the schema and every row, without schema_version's clock column.
func dump(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var out strings.Builder
	query := func(q string) [][]any {
		rows, err := db.Query(q)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		defer rows.Close()
		cols, _ := rows.Columns()
		var all [][]any
		for rows.Next() {
			vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			all = append(all, vals)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return all
	}
	for _, p := range []string{"user_version", "journal_mode", "auto_vacuum", "page_size", "application_id"} {
		fmt.Fprintln(&out, p, query("PRAGMA "+p))
	}
	for _, o := range query("SELECT type, name, sql FROM sqlite_master ORDER BY type, name") {
		fmt.Fprintln(&out, o...)
		if o[0] == "table" {
			sel := "SELECT * FROM " + fmt.Sprint(o[1])
			if o[1] == "schema_version" {
				sel = "SELECT version, wy_version FROM schema_version"
			}
			fmt.Fprintln(&out, query(sel))
		}
	}
	return out.String()
}

// A copy of the template is the database store.Open would have made.
func TestSeededEqualsMigrated(t *testing.T) {
	ctx := context.Background()
	var dumps []string
	for _, open := range []func(context.Context, string, store.Options) (*store.Store, error){store.Open, Open} {
		path := filepath.Join(t.TempDir(), "hub.db")
		migrated := 0
		st, err := open(ctx, path, store.Options{Log: func(string, ...any) { migrated++ }})
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
		if seeded := len(dumps) == 1; seeded && migrated != 0 {
			t.Fatalf("the seeded database was migrated again (%d steps)", migrated)
		}
		dumps = append(dumps, dump(t, path))
	}
	if dumps[0] != dumps[1] {
		t.Fatalf("migrated:\n%s\nseeded:\n%s", dumps[0], dumps[1])
	}
}
