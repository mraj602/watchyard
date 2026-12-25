package engine_test

import (
	"strings"
	"testing"
	"time"
)

// A rate-limit push names the reset of the limit the session is in now, not of one it hit
// earlier (the limit_hit row of the new limit arrives later, with the transcript scan).
func TestRateLimitResetNotFromAnEarlierLimit(t *testing.T) {
	h := newHarness(t, withSweep(time.Hour))
	h.stopDone(s1, 0)
	h.exec(`INSERT INTO limit_hit (session_id, ts, type, status, resets_at) VALUES (?, ?, 'five_hour', 'rejected', ?)`,
		s1, T0.UnixMilli(), at(time.Hour).UnixMilli())
	h.advanceTo(3 * time.Hour)
	h.sample("", 3*time.Hour, 70, at(6*time.Hour), 10, at(5*24*time.Hour))
	h.failure(s1, "rate_limit", 3*time.Hour)
	got := h.expectSends(1)
	if body := got[0].Msg.Payload.Body; !strings.HasPrefix(body, "Resets 18:00") {
		t.Fatalf("body %q, want the current window's reset 18:00", body)
	}
}
