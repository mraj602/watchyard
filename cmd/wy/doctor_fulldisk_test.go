//go:build !windows

package main

import (
	"os/exec"
	"strings"
	"testing"
)

// With no room for data (here a file size limit of 0) the hooks cannot record; doctor once
// called the outbox writable because creating an empty file still worked.
func TestDoctorNoRoomForData(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", `trap '' XFSZ; ulimit -f 0; exec "$0" doctor`, wyBin)
	cmd.Env = []string{"HOME=" + t.TempDir(), "WY_HOME=" + t.TempDir(), "PATH=" + t.TempDir()} // no real claude: sh needs only builtins here
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "not writable") {
		t.Fatalf("err %v\n%s", err, out)
	}
}
