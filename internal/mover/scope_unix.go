//go:build !windows

package mover

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"sync"
	"time"
)

// A session the switch starts would otherwise live in the cgroup of the timer's service: it
// would share its limits and a stop of the unit would reach it (setup.md 8.6, Own scope).

var scope struct {
	sync.Mutex
	known  bool
	prefix []string
}

// scopePrefix is the words that run a command in its own systemd user scope (nil: not Linux,
// or systemd-run cannot make one here). It is asked once per process.
func scopePrefix() []string {
	scope.Lock()
	defer scope.Unlock()
	if scope.known || runtime.GOOS != "linux" {
		return scope.prefix
	}
	scope.known = true
	bin, err := exec.LookPath("systemd-run")
	if err != nil {
		return nil
	}
	// Without a description systemd logs the whole command line to the journal: prompts, MCP
	// configs with tokens.
	base := []string{bin, "--user", "--scope", "--collect", "--quiet", "--description=Watchyard: a moved session"}
	// --expand-environment=no (systemd 254 on) keeps a "$" in a prompt as it is; an older
	// systemd-run does not know the flag and never expands in a scope.
	for _, p := range [][]string{append(slices.Clone(base), "--expand-environment=no", "--"), append(slices.Clone(base), "--")} {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		cmd := exec.CommandContext(ctx, p[0], append(slices.Clone(p[1:]), "true")...)
		cmd.Env = CleanEnv(os.Environ())
		err := cmd.Run()
		cancel()
		if err == nil {
			scope.prefix = p
			break
		}
	}
	return scope.prefix
}

// detached is the command that runs argv for a move: in its own scope where it can.
func detached(argv []string) *exec.Cmd {
	// A missing program keeps its own error: systemd-run would only exit 1.
	if p := scopePrefix(); len(p) > 0 {
		if _, err := exec.LookPath(argv[0]); err == nil {
			argv = append(slices.Clone(p), argv...)
		}
	}
	return exec.Command(argv[0], argv[1:]...)
}
