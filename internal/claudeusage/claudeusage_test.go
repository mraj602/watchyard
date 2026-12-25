package claudeusage

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const sample = `You are currently using your subscription to power your Claude Code usage

Current session: 21% used · 3h 13m of 5h · resets Dec 25, 3:20am (Asia/Kolkata)
Current week (all models): 68% used · day 3 of 7 · resets Dec 29, 9:30am (Asia/Kolkata)
Current week (Fable): 4% used · resets Dec 29, 9:30am (Asia/Kolkata)

What's contributing to your usage?
  100%  Run fewer sessions at once · up to 55 at once
`

func TestParse(t *testing.T) {
	now := time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)
	u, err := Parse(sample, now)
	if err != nil {
		t.Fatal(err)
	}
	if u.FiveHour.UsedPct != 21 || !u.FiveHour.ResetsAt.Equal(time.Date(2026, 12, 24, 21, 50, 0, 0, time.UTC)) {
		t.Errorf("5h %+v", *u.FiveHour)
	}
	if u.SevenDay.UsedPct != 68 || !u.SevenDay.ResetsAt.Equal(time.Date(2026, 12, 29, 4, 0, 0, 0, time.UTC)) {
		t.Errorf("7d %+v", *u.SevenDay)
	}
	// No window open: no reset time. A time without a date is the next one.
	u, err = Parse("Current session: 0% used\nCurrent week (all models): 3% used · resets 9am (UTC)", now)
	if err != nil || !u.FiveHour.ResetsAt.IsZero() || !u.SevenDay.ResetsAt.Equal(time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("%v %+v %+v", err, u.FiveHour, u.SevenDay)
	}
	// The year turns.
	u, err = Parse("Current session: 0% used\nCurrent week (all models): 3% used · resets Jan 2, 9am (UTC)", time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC))
	if err != nil || u.SevenDay.ResetsAt.Year() != 2027 {
		t.Errorf("%v %+v", err, u.SevenDay)
	}
	for _, bad := range []string{"", "Unknown skill: usage", "Current session: 120% used",
		"Current session: 5% used · resets tomorrow", "Current session: 5% used · resets 9am (Mars/Base)",
		// Half an answer, a level without its reset (another wording), a reset after its window.
		"Current session: 5% used · resets 11pm (UTC)",
		"Current session: 0% used\nCurrent week: 3% used · resets 9am (UTC)",
		"Current session: 0% used\nCurrent week (all models): 90% used · back at 9am (UTC)",
		"Current session: 5% used · resets 6pm (UTC)\nCurrent week (all models): 3% used · resets 9am (UTC)"} {
		if _, err := Parse(bad, now); err == nil {
			t.Errorf("no error for %q", bad)
		}
	}
}

func TestEnv(t *testing.T) {
	got := Env([]string{"HOME=/h", "CLAUDECODE=1", "CLAUDE_CODE_OAUTH_TOKEN=x", "ANTHROPIC_API_KEY=x", "CLAUDE_CONFIG_DIR=/other"}, "/h/.claude-2")
	if strings.Join(got, " ") != "HOME=/h CLAUDE_CONFIG_DIR=/h/.claude-2" {
		t.Errorf("%v", got)
	}
	if got := Env([]string{"HOME=/h", "CLAUDE_CONFIG_DIR=/other"}, ""); strings.Join(got, " ") != "HOME=/h" {
		t.Errorf("default folder: %v", got)
	}
}

func TestRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script")
	}
	dir := t.TempDir()
	now := func() time.Time { return time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC) }
	fake := func(json string) string {
		p := filepath.Join(dir, "claude")
		if err := os.WriteFile(p, []byte("#!/bin/sh\ncat <<'EOF'\n"+json+"\nEOF\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		return p
	}
	u, err := Run(context.Background(), fake(`{"num_turns":0,"result":"Current session: 7% used · resets 11pm (UTC)\nCurrent week (all models): 0% used"}`), nil, dir, now)
	if err != nil || u.FiveHour.UsedPct != 7 {
		t.Fatalf("%v %+v", err, u)
	}
	// The model answering is not a reading.
	if _, err := Run(context.Background(), fake(`{"num_turns":1,"result":"Current session: 7% used · resets 11pm (UTC)\nCurrent week (all models): 0% used"}`), nil, dir, now); err == nil {
		t.Fatal("a model's answer was taken as a reading")
	}
}
