package mover

import (
	"encoding/json"
	"io"
	"path/filepath"
	"regexp"
	"time"

	"github.com/mraj602/watchyard/internal/identity"
	"github.com/mraj602/watchyard/internal/peers"
)

// Sys is how the mover sees this machine's sessions: Claude Code's session registry in every
// config folder, the process table (no environment: keys.md 8), and tmux's panes. Tests
// fill it with fakes.
type Sys struct {
	FS   identity.FS
	Proc peers.Proc
	// Cmdline is a process's argv (nil: unreadable).
	Cmdline func(pid int) []string
	// Panes maps each tmux pane's own process to the pane id (%N); nil or empty: no tmux.
	Panes func() map[int]string
	State State
}

// Sessions lists the live sessions of the slots with their launch specs. An entry whose
// process is gone or is another process now (its start time differs) is left out.
func (y Sys) Sessions(slots []identity.Slot) []Launch {
	var panes map[int]string
	if y.Panes != nil {
		panes = y.Panes()
	}
	var out []Launch
	seen := map[string]int{} // session id -> its index in out
	for _, slot := range slots {
		for _, e := range peers.ReadRegistry(y.FS, slot) {
			if e.PID <= 0 {
				continue
			}
			live, err := y.Proc.StartTime(e.PID)
			if err != nil || !peers.ProcStartMatches(e.ProcStartString(), live) {
				continue
			}
			if i, ok := seen[e.SessionID]; ok {
				if out[i].PID != e.PID {
					// A second live process of the session (a resumed copy next to the old
					// one): no move until one is stopped.
					out[i].Copies = append(out[i].Copies, Copy{PID: e.PID, Slot: slot.Dir})
				}
				continue
			}
			d := DetectInput{PID: e.PID, ProcStart: live, SessionID: e.SessionID, Slot: slot.Dir, CWD: e.CWD, Name: e.Name,
				RegKind: e.Kind, Entrypoint: e.Entrypoint, Bridge: e.Bridge != "", Status: e.Status}
			if e.StatusUpdatedAt > 0 {
				d.StatusSince = time.UnixMilli(e.StatusUpdatedAt)
			}
			if y.Cmdline != nil {
				d.Cmdline = y.Cmdline(e.PID)
			}
			// wy's own read of a login's levels (claude -p "/usage") is not a session: it
			// is never moved.
			if usageRead(d.Cmdline) {
				continue
			}
			// A background session's process may be a pre-started spare (argv: --bg-spare
			// only); its supervisor keeps the session's own flags in its job record.
			if e.Kind == "bg" && e.JobID != "" {
				if fl, ok := jobFlags(y.FS, slot.Dir, e.JobID); ok {
					d.Cmdline = append([]string{"claude"}, fl...)
				}
			}
			// The pane is the one tmux lists above the process, never the registry's word alone:
			// pane ids count per tmux server, so on another server (tmux -L) the same %N is
			// someone else's pane, and a move respawns it.
			anc := peers.Ancestors(y.Proc, e.PID)
			for i, a := range anc {
				if p, ok := panes[a.PID]; ok {
					d.Pane, d.PaneRoot = p, i == 0
					break
				}
			}
			// A wrapper within a few levels (claude-launch scripts may sit between them).
			for i := 1; i < len(anc) && i <= 4; i++ {
				if _, ok := y.State.Run(anc[i].PID); ok {
					d.Wrapper = anc[i].PID
					break
				}
			}
			seen[e.SessionID] = len(out)
			out = append(out, Detect(d))
		}
	}
	return out
}

// usageRead: the command line is `claude -p /usage`.
func usageRead(argv []string) bool {
	for i := 0; i+1 < len(argv); i++ {
		if argv[i] == "-p" && argv[i+1] == "/usage" {
			return true
		}
	}
	return false
}

// jobFlags reads respawnFlags, the flags a background job is (re)started with, from the
// supervisor's job record <dir>/jobs/<job>/state.json. Only that field is decoded (the record
// also has the job's environment, which is never looked at: keys.md 8).
func jobFlags(fsys identity.FS, dir, job string) ([]string, bool) {
	if !jobRe.MatchString(job) {
		return nil, false
	}
	f, err := fsys.Open(filepath.Join(dir, "jobs", job, "state.json"))
	if err != nil {
		return nil, false
	}
	defer f.Close()
	var st struct {
		RespawnFlags []string `json:"respawnFlags"`
	}
	if json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&st) != nil || st.RespawnFlags == nil {
		return nil, false
	}
	return st.RespawnFlags, true
}

var jobRe = regexp.MustCompile(`^[0-9a-f]{8}$`)
