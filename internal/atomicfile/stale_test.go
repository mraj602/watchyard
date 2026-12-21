package atomicfile

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRemoveStale(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	old, fresh := TempName("a.json"), TempName("a.json")
	for name, age := range map[string]time.Duration{old: 48 * time.Hour, fresh: 0, "a.json": 48 * time.Hour, ".mine.tmp": 48 * time.Hour} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	RemoveStale(dir, 24*time.Hour, now)
	for name, want := range map[string]bool{old: false, fresh: true, "a.json": true, ".mine.tmp": true} {
		if _, err := os.Stat(filepath.Join(dir, name)); (err == nil) != want {
			t.Errorf("%s: kept = %v, want %v", name, err == nil, want)
		}
	}
}
