package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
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
