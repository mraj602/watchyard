package engine_test

import (
	"context"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/hub/push/engine"
	pushlink "github.com/mraj602/watchyard/internal/hub/push/link"
	"github.com/mraj602/watchyard/internal/hub/push/model"
)

// afterSend runs a hook once a send is out and before the engine has written its result.
type afterSend struct {
	model.Sender
	hook func(model.Message)
}

func (s *afterSend) Send(ctx context.Context, t model.Target, m model.Message) model.Result {
	r := s.Sender.Send(ctx, t, m)
	if s.hook != nil {
		s.hook(m)
	}
	return r
}

// Seen can arrive while the pass that pushed the alert is still sending (another target may
// take seconds). The phone that already has the alert must still be told to drop it.
func TestSeenWhileSendingStillDismisses(t *testing.T) {
	r := newLinkRig(t)
	r.stop()
	s := &afterSend{Sender: pushlink.New(r.lk)}
	r.eng = engine.New(engine.Config{Store: r.st, Clock: r.clk, Senders: []model.Sender{s}, Broker: r.broker,
		SweepEvery: r.sweep, PublicURL: "https://hub.example.ts.net", Link: r.lk})
	s.hook = func(m model.Message) {
		if m.Payload.Type != model.TypeAlert {
			return
		}
		if _, err := r.eng.Seen(r.ctx, m.Payload.Alert, "dev_other"); err != nil {
			t.Error(err)
		}
	}
	if err := r.eng.Start(r.ctx); err != nil {
		t.Fatal(err)
	}
	p := r.phone(4, "phone-d")
	c := r.dial(p)
	r.advanceTo(500 * time.Millisecond)
	r.askQ(s1, 0)
	r.advanceTo(60 * time.Second)

	_, first := recvBody(t, c)
	if first.Type == model.TypeAlert { // unless the dismiss collapsed it first
		_, second := recvBody(t, c)
		first = second
	}
	al := r.alertOf(s1, model.TriggerAsked)
	if first.Type != model.TypeDismiss || len(first.Alerts) != 1 || first.Alerts[0] != al.ID {
		t.Fatalf("got %+v, want a dismiss for %s", first.Payload, al.ID)
	}
	r.expectStatus(al, model.StatusSeen, "")
}
