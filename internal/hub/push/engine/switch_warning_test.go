package engine_test

import (
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/record"
)

// The switch's warnings travel as switch_digest notices (setup.md 8.6, Stale data and Trust).
// They are not the daily digest: each says what it is and keeps its own notification.
func TestSwitchWarningsAreNotTitledDigest(t *testing.T) {
	h := newHarness(t)
	for i, ep := range []string{"d:2026-11-24", "stale:1798000000000", "trust:1798000000000.0", "trust:1798000000000.1", "fail:1798000000000"} {
		ts := time.Duration(i) * time.Minute
		h.advanceTo(ts)
		h.switchNotice(ts, record.SwitchNoticePayload{Trigger: record.SwitchNoticeDigest, Episode: ep,
			SinceAt: at(ts).UTC().Format(time.RFC3339), Text: "text"})
	}
	want := []struct{ title, tag string }{
		{"gpu-box · Switch digest", "wy-u-switch_digest-" + h.machine},
		{"gpu-box · Move held back", "wy-u-switch_stale-" + h.machine},
		{"gpu-box · Trust a folder", "wy-u-switch_trust-" + h.machine + "-1798000000000.0"},
		{"gpu-box · Trust a folder", "wy-u-switch_trust-" + h.machine + "-1798000000000.1"},
		{"gpu-box · Move keeps failing", "wy-u-switch_fail-" + h.machine + "-1798000000000"},
	}
	got := h.expectSends(len(want))
	for i, w := range want {
		if p := got[i].Msg.Payload; p.Title != w.title || p.Tag != w.tag {
			t.Errorf("%d: title %q tag %q, want %q %q", i, p.Title, p.Tag, w.title, w.tag)
		}
	}
}
