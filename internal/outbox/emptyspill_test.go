package outbox

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A writer that died or hit a full disk between creating its spill file and writing it
// leaves an empty file. Prune removes it once it is old enough not to be in use.
func TestPruneRemovesEmptySpillFiles(t *testing.T) {
	o := New(t.TempDir())
	old, young := filepath.Join(o.Dir, "spill-1-OLD.jsonl"), filepath.Join(o.Dir, "spill-2-YOUNG.jsonl")
	for _, p := range []string{old, young} {
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-TornSpillAge - time.Minute)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Prune(7); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("the old empty spill file is still there (%v)", err)
	}
	if _, err := os.Stat(young); err != nil {
		t.Errorf("the young one may be in use: %v", err)
	}
}
