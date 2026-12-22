package mover

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/atomicfile"
)

// SwitchFlag is Claude Code's flag that lets a print-mode resume continue a session another
// account started (without it: "This session was started with another account").
const SwitchFlag = "--allow-account-switch"

// The values of account.move_allow_account_switch.
const (
	SwitchOff     = "off"
	SwitchSameOrg = "same-org"
	SwitchAny     = "any"
)

// SwitchAllowed says whether mode lets a session on account from continue on account to
// (account keys). An unknown mode is same-org.
func SwitchAllowed(mode, from, to string) bool {
	switch mode {
	case SwitchOff:
		return false
	case SwitchAny:
		return true
	}
	// An account whose organisation is not known is not of the same one.
	return Org(from) != "" && Org(from) == Org(to)
}

// SwitchBarred is why mode keeps a print-mode session off an account.
func SwitchBarred(mode string) string {
	if mode == SwitchOff {
		return "Claude Code continues it on another account only with " + SwitchFlag + " (account.move_allow_account_switch = off)"
	}
	return "it is of another organisation, which account.move_allow_account_switch = same-org does not send a session's history to"
}

// helpOf is what `bin --help` prints (tests replace it).
var helpOf = func(bin string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--help")
	cmd.Env = CleanEnv(os.Environ())
	return cmd.Output()
}

// knowsFlag says whether the claude at bin lists flag in its help. The answer is kept in
// <state>/move/claude_flags.json by the binary's path, size and time, so each version is asked
// once. A claude that cannot be asked counts as not knowing it (and is asked again).
func knowsFlag(st State, bin, flag string) bool {
	if p, err := exec.LookPath(bin); err == nil {
		bin = p
	}
	fi, err := os.Stat(bin) // follows the link to the installed version
	if err != nil {
		return false
	}
	key := strings.Join([]string{bin, strconv.FormatInt(fi.Size(), 10), strconv.FormatInt(fi.ModTime().UnixNano(), 10), flag}, "|")
	path := st.path("claude_flags.json")
	seen := map[string]bool{}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &seen)
	}
	if v, ok := seen[key]; ok {
		return v
	}
	out, err := helpOf(bin)
	if err != nil {
		return false
	}
	has := strings.Contains(string(out), flag)
	if len(seen) > 20 {
		seen = map[string]bool{}
	}
	seen[key] = has
	if b, err := json.Marshal(seen); err == nil && os.MkdirAll(st.Dir, 0o700) == nil {
		_ = atomicfile.Write(path, b, 0o600)
	}
	return has
}
