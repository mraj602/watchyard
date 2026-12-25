package rules

import (
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/hub/push/model"
)

// Some zones skip midnight itself (Cairo, Beirut). A quiet period ending then ends at the
// first time after the gap, not an hour before it (push.md 5.2).
func TestQuietEndOnASkippedMidnight(t *testing.T) {
	for zone, day := range map[string]time.Time{
		"Africa/Cairo": time.Date(2026, 4, 23, 0, 0, 0, 0, time.UTC),
		"Asia/Beirut":  time.Date(2026, 3, 28, 0, 0, 0, 0, time.UTC),
	} {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		q := model.QuietHours{Enabled: true, Start: "22:00", End: "00:00", TZ: zone}
		at := time.Date(day.Year(), day.Month(), day.Day(), 23, 30, 0, 0, loc)
		active, end := QuietWindow(q, at)
		want := time.Date(day.Year(), day.Month(), day.Day()+1, 1, 0, 0, 0, loc)
		if !active || !end.Equal(want) {
			t.Errorf("%s at %s: active %v until %s, want until %s", zone, at, active, end.In(loc), want)
		}
	}
}
