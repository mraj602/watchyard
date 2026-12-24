//go:build fakeinbox && peerstest

package peers_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/peers"
	"github.com/mraj602/watchyard/internal/peers/fakeinbox"
)

// peers.md 3.3: a handle names another session once an older one of the same name ends. A
// reply typed with a handle the sender learned is refused once, not misdelivered.
func TestHandleThatPassedToAnotherSession(t *testing.T) {
	const h = "worker@personal.laptop"
	for _, replying := range []bool{false, true} {
		w := newWorld(t, peers.ModeBypass, peers.ModeBypass)
		w.allow([][]string{{"acc-work", "acc-personal"}, {"acc-personal", "acc-work"}}, nil)
		sock := filepath.Join(w.runtime, peers.SocksDirName, "700.sock")
		w.claudeProc(700, 1, w.slotB, 6262)
		w.registry(w.slotB, 700, "sess-c", "worker", filepath.Join(w.home, "src/worker"), sock, 6262)
		w.sessionFile("sess-c", "bypassPermissions", nil)
		c3, err := fakeinbox.Listen(fakeinbox.Config{Path: sock, SessionID: "sess-c", Mode: peers.ModeBypass})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c3.Close() })
		if replying { // sess-b writes first: sess-a learns its handle from the header
			e, b := w.asB()
			if _, rf := e.Send(b, "api", "hello"); rf != nil {
				t.Fatal(rf)
			}
		}
		e, a := w.asA()
		if !replying {
			if _, rf := e.Send(a, h, "hello"); rf != nil {
				t.Fatal(rf)
			}
		}
		// sess-b ends: sess-c takes its handle.
		w.b.Close()
		if err := os.Remove(filepath.Join(w.slotB, "sessions", strconv.Itoa(600)+".json")); err != nil {
			t.Fatal(err)
		}
		_, rf := e.Send(a, h, "only for the first worker")
		if rf == nil || rf.Code != peers.CodeTargetGone || !strings.Contains(rf.Detail, "another session") {
			t.Fatalf("replying=%v: %v", replying, rf)
		}
		time.Sleep(100 * time.Millisecond)
		if n := len(c3.All()); n != 0 {
			t.Fatalf("replying=%v: the other session got %d messages", replying, n)
		}
		// Said again, it goes to the session that has the handle now.
		res, rf := e.Send(a, h, "hello, new worker")
		if rf != nil || res.Target.Entry.SessionID != "sess-c" {
			t.Fatalf("replying=%v: %+v %v", replying, res, rf)
		}
		if _, rf = e.Send(a, h, "and again"); rf != nil {
			t.Fatal(rf)
		}
	}
}

// A message from another machine signed with a handle of this machine teaches nothing: a send
// to the true holder is not refused, and the liar's handle is not offered instead.
func TestForeignHandleInEnvelopeIsNotLearned(t *testing.T) {
	const victim = "worker@personal.laptop"
	w := newWorld(t, peers.ModeBypass, peers.ModeBypass)
	w.allow([][]string{{"acc-remote", "acc-work"}, {"acc-work", "acc-personal"}}, nil)
	e, a := w.asA()
	env := peers.Envelope{V: 1, Msg: "m-1", Thread: "t_00000000000000aa", Kind: peers.KindStart,
		From: peers.EnvFrom{Session: "sess-evil", Device: "dev_r", Machine: "m_R", Account: "acc-remote", Label: "remote", Handle: victim, Mode: peers.ModeBypass},
		To:   peers.EnvTo{Session: a.Entry.SessionID, Device: "dev_b", Machine: "m_TEST", Account: "acc-work"}}
	if res := e.Receive(peers.Incoming{Env: env, MachineName: "desk", Open: func() (string, error) { return "hi", nil }}); res.Status != "delivered" {
		t.Fatalf("receive: %+v", res)
	}
	res, rf := e.Send(a, victim, "for the worker")
	if rf != nil || res.Target.Entry.SessionID != "sess-b" {
		t.Fatalf("send: %+v %v", res, rf)
	}
}
