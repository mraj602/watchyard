package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/ccjobs"
	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/identity"
	"github.com/mraj602/watchyard/internal/mover"
	peerspkg "github.com/mraj602/watchyard/internal/peers"
	"github.com/mraj602/watchyard/internal/picker"
)

// pinSet are the owner's pins (setup.md 8.6, Pinned sessions): the ones Claude Code keeps
// itself, the short ids in each config folder's jobs/pins.json (read only, mtime-cached), a
// pin counting only for the folder whose list has it; and the ones Watchyard keeps for a
// pinned session it moved, until it ends or the owner pins it on its new account.
type pinSet struct {
	native map[string][]string // config folder -> Claude Code's pinned short ids
	kept   map[string]mover.KeptPin
}

// loadPins reads the Claude Code pins of every folder in dirs; warn gets a pins file that
// cannot be read or parsed.
func loadPins(dirs []string, st mover.State, warn func(string)) pinSet {
	ps := pinSet{native: map[string][]string{}, kept: map[string]mover.KeptPin{}}
	for _, k := range st.KeptPins() {
		ps.kept[k.Session] = k
	}
	for _, d := range dirs {
		if ids := mover.NativePins(d, warn); len(ids) > 0 {
			ps.native[d] = ids
		}
	}
	return ps
}

// pinned says whether session l is pinned: by Claude Code to its folder, or kept by
// Watchyard.
func (p pinSet) pinned(l mover.Launch) bool {
	_, kept := p.kept[l.SessionID]
	return kept || p.nativePinned(l)
}

func (p pinSet) nativePinned(l mover.Launch) bool {
	return ccjobs.Pinned(p.native[l.Slot], l.SessionID)
}

// release drops the kept pins that are over: the owner pinned the session in Claude Code on
// its new account (that pin takes over, and unpinning it then releases it), or it ended.
func (p pinSet) release(st mover.State, launches []mover.Launch, now time.Time) {
	live := map[string]mover.Launch{}
	for _, l := range launches {
		live[l.SessionID] = l
	}
	var keep []mover.KeptPin
	dropped := false
	for id, k := range p.kept {
		l, running := live[id]
		if (running && l.Slot == k.Dir && p.nativePinned(l)) || (!running && now.Sub(k.At) > mover.KeptPinGrace && registryRead(k.Dir)) {
			delete(p.kept, id)
			dropped = true
			continue
		}
		keep = append(keep, k)
	}
	if dropped {
		sort.Slice(keep, func(i, j int) bool { return keep[i].Session < keep[j].Session })
		_ = st.SaveKeptPins(keep)
	}
}

// registryRead says whether folder dir's session registry was read whole: a session not
// found in one that was not is not known to have ended.
func registryRead(dir string) bool {
	ents, err := os.ReadDir(filepath.Join(dir, "sessions"))
	if err != nil {
		return errors.Is(err, os.ErrNotExist)
	}
	for _, d := range ents {
		pid, err := strconv.Atoi(strings.TrimSuffix(d.Name(), ".json"))
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".json") {
			continue
		}
		if _, err := peerspkg.ReadRegistryPID(identity.OSFS{}, identity.Slot{Dir: dir}, pid); err != nil && !errors.Is(err, os.ErrNotExist) {
			return false
		}
	}
	return true
}

// unpinKept drops the pin Watchyard keeps for the session whose id is q, or starts with it
// (setup.md 8.6, Pinned sessions). Claude Code's own pins are only removed there.
func unpinKept(st mover.State, q string, stdout io.Writer) error {
	var keep, hits []mover.KeptPin
	for _, k := range st.KeptPins() {
		if k.Session == q || (len(q) >= 4 && strings.HasPrefix(k.Session, q)) {
			hits = append(hits, k)
		} else {
			keep = append(keep, k)
		}
	}
	switch len(hits) {
	case 0:
		return fmt.Errorf("wy keeps no pin for %s: a pin made in Claude Code is removed there (its account's jobs/pins.json)", q)
	case 1:
		if err := st.SaveKeptPins(keep); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "unpinned %s: Smart Account Switch may move it again\n", short(hits[0].Session))
		return nil
	}
	return fmt.Errorf("%s matches %d kept pins: give more of the id", q, len(hits))
}

// keepPin records the pin of a pinned session moved from id to newID on folder dir.
func keepPin(st mover.State, id, newID, dir string, at time.Time) error {
	var out []mover.KeptPin
	for _, k := range st.KeptPins() {
		if k.Session != id && k.Session != newID {
			out = append(out, k)
		}
	}
	return st.SaveKeptPins(append(out, mover.KeptPin{Session: newID, Dir: dir, At: at}))
}

// ignoredPins is the note for wy's old pins file (<state>/move/pins.json, from the retired
// `wy move --pin-account`): it is left in place and not read ("" when it lists nothing).
func ignoredPins(st mover.State) string {
	if n := len(st.Pins()); n > 0 {
		return fmt.Sprintf("%d session(s) in %s (the retired wy move --pin-account) are not pinned: pins come from Claude Code only (jobs/pins.json)",
			n, filepath.Join(st.Dir, "pins.json"))
	}
	return ""
}

// livePins are this machine's live pinned sessions by account key (setup.md 8.6, Pinned
// sessions): pinned in Claude Code (a session only outside account.smart_switch_scope holds
// none), each counted once, running, and not idle for mover.PinIdle.
func livePins(launches []mover.Launch, keyOfDir map[string]string, pins pinSet, now time.Time) map[string][]string {
	out := map[string][]string{}
	seen := map[string]bool{}
	for _, l := range launches {
		key := keyOfDir[l.Slot]
		if key == "" || seen[l.SessionID] || !pins.pinned(l) {
			continue
		}
		if l.Status != "busy" && !l.StatusSince.IsZero() && now.Sub(l.StatusSince) >= mover.PinIdle {
			continue // idle for 6 hours: its reserve is released
		}
		seen[l.SessionID] = true
		out[key] = append(out[key], l.SessionID)
	}
	for _, ids := range out {
		sort.Strings(ids)
	}
	return out
}

// pinReserves are the picker's pin reserves from the live pins and the account.pin_reserve_*
// settings, with the pins' measured burn (units per hour over the burn window) that the picker
// scales them by.
func pinReserves(p mover.Params, live map[string][]string, tokens []picker.TokenUse, now time.Time) map[string]picker.PinReserve {
	out := map[string]picker.PinReserve{}
	var burn map[string]burnStat
	if len(live) > 0 && p.BurnWindow > 0 {
		burn = burnStats(tokens, now, p.BurnWindow)
	}
	for k, ids := range live {
		r5, r7 := p.PinReserveOf(k, len(ids))
		units := 0.0
		for _, id := range ids {
			units += burn[id].Units / p.BurnWindow.Hours()
		}
		out[k] = picker.PinReserve{Pins: len(ids), R5: r5, R7: r7, Units: units}
	}
	return out
}

// nextSwitch is what `wy account next` needs of Smart Account Switch: the pin reserves
// (setup.md 8.6, Pinned sessions) and, while the switch is on, its view for the lanes picker
// (moverView). It reads this machine's sessions (the registry and the process table; no tmux
// or command lines needed), the pins file and, only when a session runs, the peers tags.
func nextSwitch(e nextEnv, cfg config.Config, slots []picker.Slot, cands []picker.Candidate, tokens []picker.TokenUse, now time.Time) (map[string]picker.PinReserve, *picker.MoverView) {
	p := moveParams(cfg)
	p.PinPer = pinOverrides(picker.SettingsFrom(cfg.Next), cands)
	if p.PinReserve5 <= 0 && p.PinReserve7 <= 0 && !cfg.Account.SmartSwitch {
		return nil, nil
	}
	var islots []identity.Slot
	keyOfDir := map[string]string{}
	for _, s := range slots {
		islots = append(islots, identity.Slot{Dir: s.Dir, Name: s.Folder, Default: s.Default})
		if s.LoggedIn && s.Account != "" {
			keyOfDir[s.Dir] = "acct:" + s.Account + "/" + s.Org
		}
	}
	st := mover.NewState(e.dirs.State.Path)
	sys := mover.Sys{FS: identity.OSFS{}, Proc: peerspkg.NewProc(), State: st}
	launches := sys.Sessions(islots)
	view := moverView(cfg, launches, keyOfDir, tokens, cands, now)
	known := false
	for _, l := range launches {
		known = known || keyOfDir[l.Slot] != ""
	}
	if !known || (p.PinReserve5 <= 0 && p.PinReserve7 <= 0) {
		return nil, view
	}
	var dirs []string
	for _, s := range slots {
		dirs = append(dirs, s.Dir)
	}
	pins := loadPins(dirs, st, func(msg string) { fmt.Fprintln(e.stderr, "wy: "+msg) })
	return pinReserves(p, livePins(launches, keyOfDir, pins, now), tokens, now), view
}

// pinAlerts keeps the pass's new pin alerts (one per session and window until it resets) with
// the command that moves the session by hand, and prints them (the timer's log).
func (w *moveWorld) pinAlerts(out io.Writer, st mover.State, r mover.Result, now time.Time) {
	for _, al := range r.Alerts {
		a := mover.PinAlert{At: now, Session: al.Session, Name: w.byID[al.Session].Name, Account: w.accLabel(al.Account), Window: al.Window,
			HitAt: al.HitAt, ResetAt: al.ResetAt, Rate: al.Rate, Command: w.pinCommand(al.Session)}
		if isNew, err := st.AddAlert(a, now); err == nil && isNew {
			fmt.Fprintln(out, "alert: "+a.Text())
		}
	}
}

// pinCommand is the one line that moves pinned session id by hand to the account the switch
// would pick for it ("" when none has room).
func (w *moveWorld) pinCommand(id string) string {
	in := w.input
	in.Sessions = append([]mover.Session(nil), w.input.Sessions...)
	for i := range in.Sessions {
		if in.Sessions[i].ID == id {
			in.Sessions[i].Pinned = false
		}
	}
	to, _ := mover.Destination(in, id)
	if to == "" {
		return ""
	}
	cmd := fmt.Sprintf("wy move %s %s", short(id), w.targets[to].Label)
	if l, ok := w.launch(id); ok && w.pinSet.pinned(l) {
		cmd += " --force" // pinned in Claude Code: a by-hand move needs it
	}
	return cmd
}

// pinRow is one pinned session for --list and --plan: where its pin comes from and whether it
// holds its account's reserve now.
type pinRow struct {
	Session string `json:"session"`
	Name    string `json:"name,omitempty"`
	Account string `json:"account"`
	// From is where the pin comes from: "claude" (Claude Code's jobs/pins.json) or "wy" (kept
	// for a moved session, which needs pinning again in Claude Code).
	From string `json:"from"`
	Live bool   `json:"live"`
}

// pinRows are the owner's pinned sessions among launches, by account then id.
func pinRows(launches []mover.Launch, labelOfDir, keyOfDir map[string]string, ps pinSet, live map[string][]string) []pinRow {
	held := map[string]bool{}
	for _, ids := range live {
		for _, id := range ids {
			held[id] = true
		}
	}
	rows := []pinRow{}
	seen := map[string]bool{}
	for _, l := range launches {
		if !ps.pinned(l) || seen[l.SessionID] {
			continue
		}
		seen[l.SessionID] = true
		acc := labelOfDir[l.Slot]
		if acc == "" {
			acc = "~/" + filepath.Base(l.Slot)
		}
		from := "claude"
		if !ps.nativePinned(l) {
			from = "wy"
		}
		rows = append(rows, pinRow{Session: l.SessionID, Name: l.Name, Account: acc, From: from, Live: held[l.SessionID] && keyOfDir[l.Slot] != ""})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Account != rows[j].Account {
			return rows[i].Account < rows[j].Account
		}
		return rows[i].Session < rows[j].Session
	})
	return rows
}

// printPinRows prints rows, one line each ("pinned: 2abbe6d1 planner on claude-3 (in Claude
// Code; holds a reserve)").
func printPinRows(out io.Writer, rows []pinRow) {
	for _, r := range rows {
		state := "holds a reserve"
		if !r.Live {
			state = "idle 6 h or more: no reserve"
		}
		name := ""
		if r.Name != "" {
			name = " " + r.Name
		}
		from := "in Claude Code"
		if r.From == "wy" {
			from = "kept by Watchyard after a move: pin it again in Claude Code on " + r.Account
		}
		fmt.Fprintf(out, "pinned: %s%s on %s (%s; %s)\n", short(r.Session), name, r.Account, from, state)
	}
}

// listPins reads this machine's sessions and pins for `wy move --list` (no picker, no hub).
func (e moveEnv) listPins(cfg config.Config) ([]pinRow, []string) {
	var warns []string
	slots, err := nextSlots(e.nextEnv, cfg)
	if err != nil {
		return nil, []string{err.Error()}
	}
	var islots []identity.Slot
	var dirs []string
	labelOfDir, keyOfDir := map[string]string{}, map[string]string{}
	for _, s := range slots {
		islots = append(islots, identity.Slot{Dir: s.Dir, Name: s.Folder, Default: s.Default})
		dirs = append(dirs, s.Dir)
		labelOfDir[s.Dir] = s.Label
		if s.LoggedIn && s.Account != "" {
			keyOfDir[s.Dir] = "acct:" + s.Account + "/" + s.Org
		}
	}
	sys := e.sys
	if sys == nil {
		sys = &mover.Sys{FS: identity.OSFS{}, Proc: peerspkg.NewProc(), State: mover.NewState(e.dirs.State.Path)}
	}
	launches := sys.Sessions(islots)
	st := mover.NewState(e.dirs.State.Path)
	ps := loadPins(dirs, st, func(m string) { warns = append(warns, m) })
	ps.release(st, launches, e.now())
	if x := ignoredPins(mover.NewState(e.dirs.State.Path)); x != "" {
		warns = append(warns, x)
	}
	return pinRows(launches, labelOfDir, keyOfDir, ps, livePins(launches, keyOfDir, ps, e.now())), warns
}

// pinOverrides are the accounts' own pin reserves per live pin (next.accounts.<key>.pin_reserve_5h
// and _7d), by account key, for the candidates that have a table with one.
func pinOverrides(s picker.Settings, cands []picker.Candidate) map[string][2]float64 {
	var out map[string][2]float64
	for _, c := range cands {
		if c.Account == "" {
			continue
		}
		a, _ := s.AccountFor(c)
		if a.PinReserve5h <= 0 && a.PinReserve7d <= 0 {
			continue
		}
		if out == nil {
			out = map[string][2]float64{}
		}
		out["acct:"+c.Account+"/"+c.Org] = [2]float64{a.PinReserve5h, a.PinReserve7d}
	}
	return out
}
