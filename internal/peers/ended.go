package peers

import (
	"path/filepath"
	"regexp"
	"strings"
)

// idLike is a session id or a prefix of one of at least 8 characters.
var idLike = regexp.MustCompile(`^[0-9a-fA-F][0-9a-fA-F-]{7,35}$`)

// unmatched is the refusal of a send whose address named no live session (rf, peers.md
// 3.3): a hub that cannot be asked is said as such, since the session may well be on another
// machine; a session known to have ended is target_gone.
func (e Env) unmatched(to string, rf *Refusal, remoteErr error) *Refusal {
	if rf.Code != CodeUnknownTarget {
		return rf
	}
	to = strings.TrimSpace(to)
	if remoteErr != nil {
		if e.ranHere(to) {
			return Refuse(CodeTargetGone, "session %q is not running on this machine now (it ended, or its inbox does not answer), "+
				"and the hub cannot be asked whether it goes on elsewhere (%v); nothing was sent", to, remoteErr)
		}
		return Refuse(CodeHubUnreachable, "%q is not a live session of this machine, and the hub cannot be asked for other "+
			"machines' sessions now (%v); nothing was sent", to, remoteErr)
	}
	if f, ok := e.Remote.(EndedFinder); ok && to != "" {
		if ss, err := f.Ended(to); err == nil && len(ss) > 0 {
			s := ss[0]
			return Refuse(CodeTargetGone, "%s on %s (session %s) has ended; nothing was sent (if it went on under a new "+
				"session id, wy peers list shows it)", s.Handle, s.MachineName, shortID(s.Entry.SessionID))
		}
	}
	if e.ranHere(to) {
		return Refuse(CodeTargetGone, "session %q is not running on this machine now (it ended, or its inbox does not answer); "+
			"nothing was sent", to)
	}
	return rf
}

// ranHere reports whether to is the id (or a prefix) of a session one of this machine's
// config folders keeps a per-session folder of. Only folder names are looked at.
func (e Env) ranHere(to string) bool {
	if !idLike.MatchString(to) {
		return false
	}
	fsys := e.fs()
	for _, slot := range e.Slots() {
		for _, sub := range []string{"session-env", "file-history"} {
			ents, err := fsys.ReadDir(filepath.Join(slot.Dir, sub))
			if err != nil {
				continue
			}
			for _, d := range ents {
				if d.IsDir() && strings.HasPrefix(d.Name(), to) {
					return true
				}
			}
		}
	}
	return false
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
