//go:build fakeinbox && peerstest

package peers_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mraj602/watchyard/internal/peers"
)

// endedRemote is a fakeRemote whose hub knows one ended session.
type endedRemote struct{ fakeRemote }

func (r *endedRemote) Ended(to string) ([]peers.Session, error) {
	if to != "gone@remote.desk" {
		return nil, nil
	}
	return []peers.Session{{Entry: peers.RegistryEntry{SessionID: "0b0b0b0b-1111"}, Handle: "gone@remote.desk", MachineName: "desk"}}, nil
}

// peers.md 3.3: a send that matches no live session says why when it can: the hub could not
// be asked, or the session ended.
func TestSendUnmatched(t *testing.T) {
	w := newWorld(t, peers.ModeBypass, peers.ModeBypass)
	w.allow([][]string{{"acc-work", "acc-personal"}}, nil)
	e, c := w.asA()

	const ended = "12345678-aaaa-4000-8000-000000000001"
	w.write(filepath.Join(w.slotB, "session-env", ended, "x"), "")
	if _, rf := e.Send(c, ended, "hi"); rf == nil || rf.Code != peers.CodeTargetGone || !strings.Contains(rf.Detail, "not running") {
		t.Fatalf("ended here: %v", rf)
	}

	e.HubUnasked = errors.New("the wy agent is not running")
	_, rf := e.Send(c, "desk@remote.desk", "hi")
	if rf == nil || rf.Code != peers.CodeHubUnreachable || strings.Contains(rf.Detail, "matches") || !strings.Contains(rf.Detail, "agent is not running") {
		t.Fatalf("hub not asked: %v", rf)
	}
	e.HubUnasked = nil

	e.Remote = &endedRemote{}
	if _, rf := e.Send(c, "gone@remote.desk", "hi"); rf == nil || rf.Code != peers.CodeTargetGone || !strings.Contains(rf.Detail, "on desk") {
		t.Fatalf("ended elsewhere: %v", rf)
	}
	if _, rf := e.Send(c, "nobody", "hi"); rf == nil || rf.Code != peers.CodeUnknownTarget {
		t.Fatalf("unknown: %v", rf)
	}
}

// A session Claude Code resumed under a new id during a move is reached by its old id.
func TestSendToResumedOldID(t *testing.T) {
	w := newWorld(t, peers.ModeBypass, peers.ModeBypass)
	w.allow([][]string{{"acc-work", "acc-personal"}}, nil)
	e, c := w.asA()
	const old = "99999999-aaaa-4000-8000-000000000001"
	e.PastIDs = func(sid string) []string {
		if sid == "sess-b" {
			return []string{old}
		}
		return nil
	}
	for _, to := range []string{old, old[:8]} {
		res, rf := e.Send(c, to, "hi")
		if rf != nil {
			t.Fatalf("%s: %v", to, rf)
		}
		if res.Target.Entry.SessionID != "sess-b" || res.Via != to {
			t.Fatalf("%s: %+v", to, res)
		}
	}
}
