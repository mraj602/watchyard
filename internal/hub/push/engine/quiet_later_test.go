package engine_test

import (
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/hub/push/model"
)

// Quiet hours also hold what is sent after the fire: a retry of a failed send that would go
// out inside them (push.md 5.2).
func TestRetryInQuietHoursIsHeld(t *testing.T) {
	const before = 11*time.Hour - 5*time.Second // 22:59:55
	h := newHarness(t, withSweep(time.Hour))
	quietHub(h)
	h.wp.script(h.target, model.Result{Outcome: model.OutcomeRetry, HTTPStatus: 503, Err: "unavailable"})
	h.advanceTo(before - time.Minute)
	h.askQ(s1, before-time.Minute)
	h.advanceTo(before)
	h.expectSends(1) // the failed try
	h.advanceTo(at0200)
	h.expectSends(1)
	h.advanceTo(at0800)
	got := h.expectSends(2)
	if !got[1].At.Equal(at(at0800)) {
		t.Fatalf("retry at %v", got[1].At)
	}
}

// The same for pushes the flood cap held until a time inside quiet hours.
func TestFloodReleaseInQuietHoursIsHeld(t *testing.T) {
	const start = 11*time.Hour - 2*time.Minute // 22:58
	h := newHarness(t, withSweep(time.Hour))
	quietHub(h)
	for i := 0; i < 8; i++ {
		ts := start + time.Duration(i)*10*time.Second
		h.advanceTo(ts)
		h.sample(string(rune('a'+i))+"@example.com", ts, 85, at(30*time.Hour), 10, at(5*24*time.Hour))
	}
	h.expectSends(6) // the cap; two are held until 23:08
	h.advanceTo(at0200)
	h.expectSends(6)
	h.advanceTo(at0800)
	got := h.expectSends(7)
	if !got[6].At.Equal(at(at0800)) || len(got[6].Msg.Payload.Alerts) != 2 {
		t.Fatalf("%v %+v", got[6].At, got[6].Msg.Payload)
	}
}
