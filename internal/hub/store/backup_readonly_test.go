package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestBackupFileChangesNothing(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	src, to := filepath.Join(dir, "hub.db"), filepath.Join(dir, "backups", "b.db")
	old := LatestVersion() - 1
	oldHub(t, src, old)
	if err := BackupFile(ctx, src, to); err != nil {
		t.Fatal(err)
	}
	if got := versionOfFile(t, src); got != old {
		t.Fatalf("the database was migrated to v%d by a backup", got)
	}
	if got := versionOfFile(t, to); got != old {
		t.Fatalf("the copy is v%d, want v%d", got, old)
	}
	missing := filepath.Join(dir, "nothing", "hub.db")
	if err := BackupFile(ctx, missing, filepath.Join(dir, "empty.db")); err == nil {
		t.Fatal("backup of a missing database succeeded")
	}
	for _, p := range []string{missing, filepath.Join(dir, "empty.db")} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("%s was made", p)
		}
	}
}
