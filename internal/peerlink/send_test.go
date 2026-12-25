package peerlink

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/identity"
	"github.com/mraj602/watchyard/internal/keys"
	"github.com/mraj602/watchyard/internal/link"
	"github.com/mraj602/watchyard/internal/peers"
)

// slowHub answers a sending agent: it ignores the first dropLists directory requests, the
// link refuses the first failMsgs peer_msg frames, and the first muteMsgs that get through
// are never acked. Message ids it received are in msgs.
type slowHub struct {
	r     *Remote
	reply peers.PeersReply

	mu                            sync.Mutex
	dropLists, failMsgs, muteMsgs int
	msgs                          []string
	onMute                        func() // called once, for the first message not acked
}

func (h *slowHub) Send(_ context.Context, v any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	answer := func(t string, x any) {
		b, _ := json.Marshal(x)
		go h.r.Ephemeral(t, b)
	}
	switch q := v.(type) {
	case peers.PeersListUp:
		if h.dropLists > 0 {
			h.dropLists--
			return nil
		}
		rep := h.reply
		rep.ID = q.ID
		answer(link.TypePeers, rep)
	case peers.PeerMsgUp:
		if h.failMsgs > 0 {
			h.failMsgs--
			return errors.New("link reconnecting")
		}
		var e peers.Envelope
		raw, _ := q.Doc.BodyBytes()
		_ = json.Unmarshal(raw, &e)
		h.msgs = append(h.msgs, e.Msg)
		if h.muteMsgs > 0 {
			h.muteMsgs--
			if f := h.onMute; f != nil {
				h.onMute = nil
				go f()
			}
			return nil
		}
		answer(link.TypePeerAck, peers.PeerAck{V: 1, Msg: e.Msg, Status: "queued"})
	}
	return nil
}

// sendSetup is a machine with certified keys whose hub lists one session on another machine.
func sendSetup(t *testing.T) (*Remote, *slowHub, func(msg, text string) peers.Outgoing) {
	t.Helper()
	now := time.Now()
	seed := func(b byte) []byte { return bytes.Repeat([]byte{b}, 32) }
	hub, owner := ed25519.NewKeyFromSeed(seed(1)), ed25519.NewKeyFromSeed(seed(4))
	state := t.TempDir()
	for file, k := range map[string]ed25519.PrivateKey{keys.HubPinFile: hub, keys.OwnerPinFile: owner} {
		if err := keys.SetPin(keys.Path(state, file), keys.NewPin(k.Public().(ed25519.PublicKey), keys.PinHand, now)); err != nil {
			t.Fatal(err)
		}
	}
	certs := map[string]keys.Doc{}
	for i, id := range []string{"dev_a", "dev_b"} {
		dk, err := keys.NewDeviceKeys(now, bytes.NewReader(bytes.Repeat([]byte{byte(7 + i)}, 64)))
		if err != nil {
			t.Fatal(err)
		}
		dk.Device = id
		pub, _ := dk.Public()
		machine := []string{"m_a", "m_b"}[i]
		body := keys.NewCertBody(id, "machine", id, machine, pub, keys.RegQR, keys.Fingerprint(hub.Public().(ed25519.PublicKey)), now)
		raw, _ := json.Marshal(body)
		d := keys.NewDoc(keys.TypeDeviceCert, raw)
		if err := d.Sign(keys.ByHub, hub); err != nil {
			t.Fatal(err)
		}
		if err := d.Sign(keys.ByOwner, owner); err != nil {
			t.Fatal(err)
		}
		certs[id] = d
		if i == 0 {
			if err := keys.WriteDeviceKeys(state, dk); err != nil {
				t.Fatal(err)
			}
		}
	}
	dev := "dev_b"
	r := New(peers.Env{State: state, Machine: identity.Machine{ID: "m_a", Name: "a"}}, nil)
	r.ListWait, r.AckWait, r.RetryWait, r.Fresh = 100*time.Millisecond, 200*time.Millisecond, time.Millisecond, -1
	h := &slowHub{r: r, reply: peers.PeersReply{V: 1, Certs: certs, Sessions: []peers.WireSession{
		{Session: "sess-b", Handle: "api@work.b", MachineID: "m_b", Machine: "b", Account: "acc-b", Device: &dev}}}}
	r.Link = h
	out := func(msg, text string) peers.Outgoing {
		return peers.Outgoing{Msg: msg, Thread: "t_3a9e000000000000", Kind: peers.KindStart,
			From: peers.Session{Entry: peers.RegistryEntry{SessionID: "sess-a"}, Account: "acc-a", Handle: "me@work.a"},
			To:   peers.Session{Entry: peers.RegistryEntry{SessionID: "sess-b"}, Handle: "api@work.b"},
			Text: text, TTL: time.Hour}
	}
	return r, h, out
}

// peers.md 4.3: a lost directory answer and a frame the link did not take are tried again
// inside the send.
func TestSendSurvivesASlowHub(t *testing.T) {
	r, h, out := sendSetup(t)
	h.dropLists, h.failMsgs = 1, 2
	p, rf := r.Send(out("m-1", "hi"))
	if rf != nil || p.Unconfirmed || p.Msg != "m-1" || len(h.msgs) != 1 {
		t.Fatalf("send: %+v %v (frames %v)", p, rf, h.msgs)
	}
	// A lost ack: the same envelope goes again halfway through the wait.
	h.muteMsgs = 1
	p, rf = r.Send(out("m-2", "again"))
	if rf != nil || p.Unconfirmed || len(h.msgs) != 3 || h.msgs[1] != "m-2" || h.msgs[2] != "m-2" {
		t.Fatalf("lost ack: %+v %v (frames %v)", p, rf, h.msgs)
	}
}

// The same text sent again after an unconfirmed or failed send keeps its message id, so the
// hub and the receiver take it once; other text and a confirmed send get new ids.
func TestResendAfterNoAnswerKeepsTheMessageID(t *testing.T) {
	r, h, out := sendSetup(t)
	h.muteMsgs = 2
	p, rf := r.Send(out("m-1", "deploy done"))
	if rf != nil || !p.Unconfirmed {
		t.Fatalf("send: %+v %v", p, rf)
	}
	p, rf = r.Send(out("m-2", "deploy done"))
	if rf != nil || !p.Copy || p.Msg != "m-1" || h.msgs[len(h.msgs)-1] != "m-1" {
		t.Fatalf("resend: %+v %v (frames %v)", p, rf, h.msgs)
	}
	p, rf = r.Send(out("m-3", "something else"))
	if rf != nil || p.Copy || p.Msg != "m-3" {
		t.Fatalf("other text: %+v %v", p, rf)
	}
	h.failMsgs = sendTries
	if _, rf = r.Send(out("m-4", "lost")); rf == nil || rf.Code != peers.CodeHubUnreachable {
		t.Fatalf("link down: %v", rf)
	}
	if p, rf = r.Send(out("m-5", "lost")); rf != nil || p.Msg != "m-4" {
		t.Fatalf("after link down: %+v %v", p, rf)
	}
}

// A send whose ack was lost but whose final status was reported to the sender is over: the
// same text said again on purpose is a new message, not a copy that is never delivered.
func TestResendAfterAReportedFinalIsANewMessage(t *testing.T) {
	for _, status := range []string{"delivered", peers.CodeRejected} {
		r, h, out := sendSetup(t)
		h.muteMsgs = 2
		h.onMute = func() { // the hub has the message, and the ack wait has not ended
			b, _ := json.Marshal(peers.PeerStatusBody{V: 1, Msg: "m-1", Status: status})
			_ = r.Queued(context.Background(), link.TypePeerStatus, 1, b)
		}
		p, rf := r.Send(out("m-1", "continue"))
		if rf != nil {
			t.Fatal(rf)
		}
		if f, ok := p.Wait(time.Second); !ok || f.Status != status {
			t.Fatalf("%s: final %+v %v", status, f, ok)
		}
		if p, rf = r.Send(out("m-2", "continue")); rf != nil || p.Copy || p.Msg != "m-2" {
			t.Fatalf("%s: said again: %+v %v", status, p, rf)
		}
	}
}

// A session a move resumed under a new id between the two sends is still the same session: the
// first message reaches it by its old id, so the second must be that message.
func TestResendAfterAForkKeepsTheMessageID(t *testing.T) {
	for _, who := range []string{"target", "sender"} {
		r, h, out := sendSetup(t)
		h.muteMsgs = 2
		if p, rf := r.Send(out("m-1", "deploy done")); rf != nil || !p.Unconfirmed {
			t.Fatalf("send: %+v %v", p, rf)
		}
		again := out("m-2", "deploy done")
		if who == "target" {
			h.reply.Sessions[0].Session, h.reply.Sessions[0].PastIDs = "sess-c", []string{"sess-b"}
			again.To.Entry.SessionID, again.To.PastIDs = "sess-c", []string{"sess-b"}
		} else {
			again.From.Entry.SessionID, again.From.PastIDs = "sess-d", []string{"sess-a"}
		}
		if p, rf := r.Send(again); rf != nil || !p.Copy || p.Msg != "m-1" {
			t.Fatalf("%s resumed under a new id: %+v %v (frames %v)", who, p, rf, h.msgs)
		}
	}
}
