package mover

import (
	"errors"
	"io/fs"
	"os"
	"sync"
	"time"

	"github.com/mraj602/watchyard/internal/ccjobs"
)

// Claude Code keeps its own pins per config folder: <dir>/jobs/pins.json, a JSON array of
// short session ids (the first 8 characters). A session listed there is pinned to that
// account; these are the only pins (setup.md 8.6, Pinned sessions). Watchyard only reads the
// file; it never writes it. internal/ccjobs holds the path, the format and the match.

type nativeEntry struct {
	mod  time.Time
	size int64
	ids  []string
	err  error
}

var nativeCache = struct {
	sync.Mutex
	files map[string]nativeEntry
}{files: map[string]nativeEntry{}}

// NativePins are the Claude Code pins of config folder dir, read again only when the file's
// modification time or size changed. A missing file is no pins; one that cannot be read or
// parsed is no pins too, and warn (when not nil) is told why (the switch's log keeps each
// warning once: State.Changed).
func NativePins(dir string, warn func(string)) []string {
	path := ccjobs.PinsFile(dir)
	fi, err := os.Stat(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			nativeWarn("Claude Code pins not read ("+err.Error()+"): taken as none", warn)
		}
		return nil
	}
	nativeCache.Lock()
	e, ok := nativeCache.files[path]
	nativeCache.Unlock()
	if !ok || !e.mod.Equal(fi.ModTime()) || e.size != fi.Size() {
		e = nativeEntry{mod: fi.ModTime(), size: fi.Size()}
		b, rerr := os.ReadFile(path)
		if rerr == nil {
			e.ids, rerr = ccjobs.ParsePins(b)
		}
		e.err = rerr
		nativeCache.Lock()
		nativeCache.files[path] = e
		nativeCache.Unlock()
	}
	if e.err != nil {
		nativeWarn("Claude Code pins in "+path+" not understood ("+e.err.Error()+"): taken as none", warn)
		return nil
	}
	return e.ids
}

func nativeWarn(msg string, warn func(string)) {
	if warn != nil {
		warn(msg)
	}
}
