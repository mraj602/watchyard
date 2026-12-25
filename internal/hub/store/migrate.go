package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/mraj602/watchyard/internal/hub/hublock"
	"github.com/mraj602/watchyard/internal/version"
)

// Migrations live in migrations/NNNN_name.sql. 0001 is version 1 of docs/spec/schema.sql
// (byte for byte); every later file is one step. docs/spec/schema.sql is always the full
// current schema, and a test checks that running every migration gives the same
// sqlite_schema as loading it.
//
//go:embed migrations/*.sql
var migrationFS embed.FS

// Migration is one numbered schema step.
type Migration struct {
	Version int
	Name    string
	SQL     string
}

// Migrations returns the embedded migrations in order.
func Migrations() ([]Migration, error) {
	ents, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return nil, err
	}
	var out []Migration
	for _, e := range ents {
		name := e.Name()
		if !strings.HasSuffix(name, ".sql") {
			continue
		}
		num, _, ok := strings.Cut(name, "_")
		v, err := strconv.Atoi(num)
		if !ok || err != nil {
			return nil, fmt.Errorf("store: migration %s: name must be NNNN_name.sql", name)
		}
		b, err := migrationFS.ReadFile("migrations/" + name)
		if err != nil {
			return nil, err
		}
		out = append(out, Migration{Version: v, Name: name, SQL: string(b)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	for i, m := range out {
		if m.Version != i+1 {
			return nil, fmt.Errorf("store: migrations must be numbered 1..n, found %d at %d", m.Version, i+1)
		}
	}
	return out, nil
}

// LatestVersion is the schema version this binary migrates to.
func LatestVersion() int {
	m, err := Migrations()
	if err != nil || len(m) == 0 {
		return 0
	}
	return m[len(m)-1].Version
}

// currentVersion reads schema_version; 0 for an empty database.
func currentVersion(ctx context.Context, db interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}) (int, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = 'schema_version'`).Scan(&n); err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, nil
	}
	var v sql.NullInt64
	if err := db.QueryRowContext(ctx, `SELECT max(version) FROM schema_version`).Scan(&v); err != nil {
		return 0, err
	}
	return int(v.Int64), nil
}

// SchemaVersion is the database's current schema version.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	return currentVersion(ctx, s.r)
}

func tooNew(cur, latest int) error {
	return fmt.Errorf("store: database schema is v%d, this wy knows up to v%d: upgrade wy", cur, latest)
}

func (s *Store) migrate(ctx context.Context, opt Options) error {
	ms, err := Migrations()
	if err != nil {
		return err
	}
	cur, err := currentVersion(ctx, s.w)
	if err != nil {
		return fmt.Errorf("store: read schema version: %w", err)
	}
	latest := ms[len(ms)-1].Version
	if cur > latest {
		return tooNew(cur, latest)
	}
	if cur == latest {
		return nil
	}
	// A hub of an older version goes on writing into the schema it was started with: it
	// would fill no table or column this migration adds, and could not start again. The lock
	// is held until the migration is over, so no hub starts in the middle of it either.
	if cur > 0 && opt.NotUnderRunningHub {
		lock, err := hublock.Acquire(filepath.Dir(s.path))
		if errors.Is(err, hublock.ErrHeld) {
			return fmt.Errorf("store: a wy hub, or a command migrating for one, is running on this database (schema v%d, this wy has v%d): if the hub was just started with this wy it is migrating, so wait; otherwise restart the hub with this wy first", cur, latest)
		}
		if err != nil {
			return fmt.Errorf("store: %w", err)
		}
		defer lock.Release()
		// Whoever held the lock a moment ago may have migrated.
		if cur, err = currentVersion(ctx, s.w); err != nil {
			return fmt.Errorf("store: read schema version: %w", err)
		}
		if cur > latest {
			return tooNew(cur, latest)
		}
		if cur == latest {
			return nil
		}
	}
	bak := ""
	if cur > 0 && !opt.NoBackupBeforeMigrate {
		removePartialCopies(s.path)
		bak = fmt.Sprintf("%s.pre-v%d-%s.bak", s.path, latest, s.now().UTC().Format("20060102T150405Z"))
		if err := vacuumInto(ctx, s.w, bak); err != nil {
			return fmt.Errorf("store: copy before migrating: %w", err)
		}
		opt.Log("store: copied v%d database to %s before migrating", cur, bak)
	}
	// All steps in one transaction: a failure or a kill half way leaves the schema the
	// previous hub runs on.
	was := cur
	err = s.Write(ctx, func(tx *Tx) error {
		// Another process may have migrated while this one made its copy.
		if cur, err = currentVersion(ctx, tx); err != nil {
			return fmt.Errorf("store: read schema version: %w", err)
		}
		if cur > latest {
			return tooNew(cur, latest)
		}
		for _, m := range ms[cur:] {
			if _, err := tx.exec(m.SQL); err != nil {
				return fmt.Errorf("store: migration %s: %w", m.Name, err)
			}
			if _, err := tx.exec(`INSERT OR REPLACE INTO schema_version (version, applied_at, wy_version) VALUES (?, ?, ?)`,
				m.Version, tx.NowMS(), version.Version); err != nil {
				return err
			}
		}
		// An owner row exists from the start: every owner_id defaults to 'owner'.
		_, err := tx.exec(`INSERT OR IGNORE INTO owner (id, created_at) VALUES ('owner', ?)`, tx.NowMS())
		return err
	})
	if err != nil {
		// The database is as it was, so the copy adds nothing; kept, every restart of a
		// service that cannot migrate would add one until the disk is full.
		// ctx may be what stopped the migration (SIGTERM).
		if v, verr := currentVersion(context.WithoutCancel(ctx), s.w); bak != "" && verr == nil && v == was {
			_ = os.Remove(bak)
		}
		return err
	}
	for _, m := range ms[cur:] {
		opt.Log("store: migrated to v%d (%s)", m.Version, m.Name)
	}
	return nil
}

// removePartialCopies removes the unfinished pre-migration copies of attempts that were
// killed: each can be as big as the database, and a service restarts again and again. If
// another process is writing one now, its rename fails and it does not migrate.
func removePartialCopies(db string) {
	ents, _ := os.ReadDir(filepath.Dir(db))
	for _, e := range ents {
		if n := e.Name(); strings.HasPrefix(n, filepath.Base(db)+".pre-v") && strings.Contains(n, ".bak.part-") {
			_ = os.Remove(filepath.Join(filepath.Dir(db), n))
		}
	}
}

// vacuumIntoStarted is a test seam: it sees the file the copy is being written to.
var vacuumIntoStarted func(part string)

// vacuumInto copies the database to `to`, which must not exist. The copy is written to
// `<to>.part-*` and renamed when it is complete and on disk, so a process that is killed
// half way never leaves a truncated file under a backup's name.
func vacuumInto(ctx context.Context, db *sql.DB, to string) (err error) {
	if _, err := os.Lstat(to); err == nil {
		return fmt.Errorf("%s already exists", to)
	}
	// An empty file made private first (CreateTemp: 0600): SQLite accepts an existing empty
	// target, and the copy never exists with the default umask mode.
	f, err := os.CreateTemp(filepath.Dir(to), filepath.Base(to)+".part-*")
	if err != nil {
		return err
	}
	defer f.Close()
	part := f.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(part)
			_ = os.Remove(part + "-journal")
		}
	}()
	if vacuumIntoStarted != nil {
		vacuumIntoStarted(part)
	}
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, part); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(part, to); err != nil {
		return err
	}
	// Best effort: the copy is complete; this makes its new name survive a power cut
	// (Windows cannot sync a folder).
	if d, derr := os.Open(filepath.Dir(to)); derr == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}
