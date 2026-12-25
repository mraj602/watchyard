package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestUpdateLockOfAGoneProcess(t *testing.T) {
	dir := t.TempDir()
	lock := filepath.Join(dir, "update.lock")
	// A process that has ended and been waited for.
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	part := filepath.Join(dir, "update", ".wy_1.0.0_linux_amd64.tar.gz.part-1")
	if err := os.MkdirAll(filepath.Dir(part), 0o700); err != nil {
		t.Fatal(err)
	}
	for p, s := range map[string]string{lock: strconv.Itoa(cmd.Process.Pid) + "\n", part: "half"} {
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	unlock, err := lockUpdate(dir)
	if err != nil {
		t.Fatalf("lock of a gone process was not taken over: %v", err)
	}
	if _, err := os.Stat(part); !os.IsNotExist(err) {
		t.Errorf("partial download kept: %v", err)
	}
	// Held by a running process (this one): refused.
	if _, err := lockUpdate(dir); err == nil {
		t.Error("second lock while the first is held")
	}
	unlock()
}

// Several updates that find the same abandoned lock: one takes it over, and never two at once
// (a second one must not remove the lock the first has just made).
func TestUpdateLockTakeOverIsExclusive(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	gone := []byte(strconv.Itoa(cmd.Process.Pid) + "\n")
	dir := t.TempDir()
	for round := 0; round < 300; round++ {
		if err := os.WriteFile(filepath.Join(dir, "update.lock"), gone, 0o600); err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		var holders, most atomic.Int32
		var wg sync.WaitGroup
		for i := 0; i < 6; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				unlock, err := lockUpdate(dir)
				if err != nil {
					return
				}
				if n := holders.Add(1); n > most.Load() {
					most.Store(n)
				}
				time.Sleep(200 * time.Microsecond)
				holders.Add(-1)
				unlock()
			}()
		}
		close(start)
		wg.Wait()
		if most.Load() != 1 {
			t.Fatalf("round %d: %d updates held the lock at once", round, most.Load())
		}
	}
}

// An update that runs longer than updateLockStale (a slow download) still holds its lock.
func TestUpdateLockOfALongRunIsKept(t *testing.T) {
	dir := t.TempDir()
	unlock, err := lockUpdate(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	old := time.Now().Add(-2 * updateLockStale)
	if err := os.Chtimes(filepath.Join(dir, "update.lock"), old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := lockUpdate(dir); err == nil {
		t.Error("the lock of a running update was taken over")
	}
}
