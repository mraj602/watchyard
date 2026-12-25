package main

// `wy account refresh` reads an account's usage now with `claude -p "/usage"` and records it
// as a limit_sample (setup.md 8.5, Refresh a stale reading). Headless sessions have no status
// line, so an account that only runs them is never read otherwise.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/claudeusage"
	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/detach"
	"github.com/mraj602/watchyard/internal/identity"
	"github.com/mraj602/watchyard/internal/mover"
	"github.com/mraj602/watchyard/internal/outbox"
	"github.com/mraj602/watchyard/internal/paths"
	"github.com/mraj602/watchyard/internal/picker"
	"github.com/mraj602/watchyard/internal/record"
	"github.com/mraj602/watchyard/internal/version"
)

const (
	// refreshEvery: at most one automatic read of an account in this long.
	refreshEvery = 15 * time.Minute
	// refreshTimeout bounds one claude run (45 s seen on a busy machine).
	refreshTimeout = 2 * time.Minute
)

// start runs `wy <args>` in the background.
func (e nextEnv) start(args []string) error {
	if e.spawn != nil {
		return e.spawn(args)
	}
	if e.getenv("WY_NO_SPAWN") == "1" {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return detach.Start(exe, args, nil)
}

// refreshStale starts a background read of every draining account whose reading is stale
// (next.refresh_stale), at most once per account per refreshEvery.
func refreshStale(e nextEnv, ranked []picker.Ranked) {
	dir := filepath.Join(e.dirs.State.Path, "next", "refresh")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	var folders []string
	for _, r := range ranked {
		if !r.Stale || r.Lanes == nil || r.Lanes.Drain == nil || !r.Lanes.Drain.On {
			continue
		}
		// One stamp per account: folders logged in to the same one share it.
		key := r.Email + "|" + r.Seat
		if key == "|" {
			key = r.Dir
		}
		stamp := filepath.Join(dir, fmt.Sprintf("%x.stamp", sha256.Sum256([]byte(key))))
		if detach.Debounce(stamp, refreshEvery, e.now()) {
			folders = append(folders, r.Folder)
		}
	}
	if len(folders) > 0 {
		_ = e.start(append([]string{"account", "refresh"}, folders...))
	}
}

func runAccountRefresh(args []string, stdout, stderr io.Writer) error {
	pe := paths.FromOS()
	d, err := paths.Resolve(pe)
	if err != nil {
		return err
	}
	if pe.Home == "" {
		return errors.New("cannot find the home folder")
	}
	return accountRefresh(context.Background(), nextEnv{home: pe.Home, dirs: d, getenv: os.Getenv, now: time.Now,
		stdout: stdout, stderr: stderr}, args)
}

func accountRefresh(ctx context.Context, e nextEnv, args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		fmt.Fprintln(e.stderr, "usage: wy account refresh <folder|label>...")
		return errUsage
	}
	cfg := config.Defaults()
	if f, err := config.Load(e.dirs.Config.Path); err == nil {
		if c, err := f.Typed(); err == nil {
			cfg = c
		}
	}
	slots, err := nextSlots(e, cfg)
	if err != nil {
		return err
	}
	m, err := identity.LoadOrCreateMachine(e.dirs.State.Path, identity.MachineOptions{})
	if err != nil {
		return err
	}
	ob := outbox.New(filepath.Join(e.dirs.State.Path, "outbox"))
	ob.NoFsync = !cfg.Outbox.Fsync
	failed := false
	for _, name := range args {
		var s *picker.Slot
		for i := range slots {
			if slots[i].Folder == name || slots[i].Label == name || slots[i].Dir == name {
				s = &slots[i]
				break
			}
		}
		if s == nil || !s.LoggedIn || s.Account == "" {
			fmt.Fprintf(e.stderr, "wy account refresh: %s: no logged-in account of this machine\n", name)
			failed = true
			continue
		}
		dir := s.Dir
		if s.Default {
			dir = ""
		}
		read := e.usage
		if read == nil {
			read = e.readUsage
		}
		c, cancel := context.WithTimeout(ctx, refreshTimeout)
		u, err := read(c, dir)
		cancel()
		if err == nil {
			err = appendUsage(ob, m.ID, *s, u, e.now())
		}
		if err != nil {
			fmt.Fprintf(e.stderr, "wy account refresh: %s: %v\n", name, err)
			failed = true
			continue
		}
		fmt.Fprintf(e.stdout, "%s: 5h %s, week %s\n", name, usageText(u.FiveHour), usageText(u.SevenDay))
	}
	if failed {
		return exitWith(1, nil)
	}
	return nil
}

func usageText(w *claudeusage.Window) string {
	if w == nil {
		return "not shown"
	}
	return fmt.Sprintf("%.0f%% used", w.UsedPct)
}

// readUsage runs claude -p "/usage" for the folder, in an empty folder of wy's own.
func (e nextEnv) readUsage(ctx context.Context, dir string) (claudeusage.Usage, error) {
	cwd := filepath.Join(e.dirs.State.Path, "next", "refresh")
	if err := os.MkdirAll(cwd, 0o700); err != nil {
		return claudeusage.Usage{}, err
	}
	environ := e.environ
	if environ == nil {
		environ = os.Environ
	}
	bin := mover.ClaudeBin()
	if _, err := exec.LookPath(bin); err != nil {
		return claudeusage.Usage{}, err
	}
	return claudeusage.Run(ctx, bin, claudeusage.Env(environ(), dir), cwd, e.now)
}

// appendUsage records the reading as the status line's would be, for the slot's login.
func appendUsage(ob *outbox.Outbox, machine string, s picker.Slot, u claudeusage.Usage, now time.Time) error {
	limits := map[string]any{}
	for key, w := range map[string]*claudeusage.Window{"five_hour": u.FiveHour, "seven_day": u.SevenDay} {
		if w == nil {
			continue
		}
		v := map[string]any{"used_percentage": w.UsedPct}
		if !w.ResetsAt.IsZero() {
			v["resets_at"] = record.FormatTime(w.ResetsAt)
		}
		limits[key] = v
	}
	b, err := json.Marshal(map[string]any{"rate_limits": limits})
	if err != nil {
		return err
	}
	r, err := record.NewLimitSample(record.Meta{Machine: machine, Slot: s.Folder, Client: "wy/" + version.Version, Now: now,
		Seat: &record.Seat{Account: s.Account, Org: s.Org, Email: s.Email, Src: "claude_json"}}, b)
	if err != nil {
		return err
	}
	_, err = ob.Append(r)
	return err
}
