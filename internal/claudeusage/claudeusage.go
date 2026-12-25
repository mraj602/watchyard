// Package claudeusage reads a Claude login's usage levels from `claude -p "/usage"`
// (setup.md 8.5, Refresh a stale reading). The command is answered by Claude Code itself: no
// model is asked and nothing is spent. Watchyard never reads the login's token; claude does.
//
// Depends on: nothing inside the module.
package claudeusage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Window is one limit window as /usage prints it. ResetsAt is zero when none is printed (no
// window open, 0% used).
type Window struct {
	UsedPct  float64
	ResetsAt time.Time
}

// Usage holds the windows read (Parse returns both or an error).
type Usage struct{ FiveHour, SevenDay *Window }

var (
	lineRe  = regexp.MustCompile(`^(Current session|Current week \(all models\)):\s*(\d+(?:\.\d+)?)% used(.*)$`)
	resetRe = regexp.MustCompile(`resets (?:([A-Z][a-z]{2} \d{1,2})(?:,| at) )?(\d{1,2}(?::\d{2})?(?:am|pm)) \(([^)]+)\)`)
)

// Parse reads the text /usage prints. A line it does not fully understand is an error: a
// wrong reading is worse than none.
func Parse(text string, now time.Time) (Usage, error) {
	var u Usage
	for _, line := range strings.Split(text, "\n") {
		m := lineRe.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		pct, err := strconv.ParseFloat(m[2], 64)
		if err != nil || pct < 0 || pct > 100 {
			return Usage{}, fmt.Errorf("usage: bad percentage in %q", line)
		}
		w := &Window{UsedPct: pct}
		if strings.Contains(m[3], "resets") {
			r := resetRe.FindStringSubmatch(m[3])
			if r == nil {
				return Usage{}, fmt.Errorf("usage: reset time not understood in %q", line)
			}
			if w.ResetsAt, err = resetTime(r[1], r[2], r[3], now); err != nil {
				return Usage{}, err
			}
		}
		if w.UsedPct > 0 && w.ResetsAt.IsZero() {
			return Usage{}, fmt.Errorf("usage: no reset time in %q", line)
		}
		length := 7 * 24 * time.Hour
		if m[1] == "Current session" {
			u.FiveHour, length = w, 5*time.Hour
		} else {
			u.SevenDay = w
		}
		if w.ResetsAt.Sub(now) > length+time.Hour {
			return Usage{}, fmt.Errorf("usage: the reset in %q is after its window ends", line)
		}
	}
	// One level alone would make the account's reading fresh with the other one old.
	if u.FiveHour == nil || u.SevenDay == nil {
		return Usage{}, errors.New("usage: not both levels in the answer")
	}
	return u, nil
}

// resetTime is the next instant at clock (on date, when printed) in zone, allowing an hour
// back for a reset that just passed.
func resetTime(date, clock, zone string, now time.Time) (time.Time, error) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, fmt.Errorf("usage: unknown time zone %q", zone)
	}
	layout := "3pm"
	if strings.Contains(clock, ":") {
		layout = "3:04pm"
	}
	c, err := time.Parse(layout, clock)
	if err != nil {
		return time.Time{}, fmt.Errorf("usage: bad reset time %q", clock)
	}
	from := now.In(loc).Add(-time.Hour)
	if date == "" {
		t := time.Date(from.Year(), from.Month(), from.Day(), c.Hour(), c.Minute(), 0, 0, loc)
		if t.Before(from) {
			t = t.AddDate(0, 0, 1)
		}
		return t.UTC(), nil
	}
	d, err := time.Parse("Jan 2", date)
	if err != nil {
		return time.Time{}, fmt.Errorf("usage: bad reset date %q", date)
	}
	t := time.Date(from.Year(), d.Month(), d.Day(), c.Hour(), c.Minute(), 0, 0, loc)
	if t.Before(from) {
		t = t.AddDate(1, 0, 0)
	}
	return t.UTC(), nil
}

// Args are the arguments of the one claude run: print mode, no transcript, no hooks and no
// MCP servers (it must not appear as work, or start anything).
var Args = []string{"-p", "/usage", "--output-format", "json", "--no-session-persistence",
	"--strict-mcp-config", "--settings", `{"disableAllHooks":true}`}

// Env is base for reading the login of the config folder dir ("" for the default folder):
// without the calling session's variables and without any key or token that would answer
// for another login.
func Env(base []string, dir string) []string {
	out := make([]string, 0, len(base)+1)
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if k == "CLAUDECODE" || k == "CLAUDE_CONFIG_DIR" || k == "CLAUDE_EFFORT" || strings.HasPrefix(k, "CLAUDE_CODE_") ||
			k == "ANTHROPIC_API_KEY" || k == "ANTHROPIC_AUTH_TOKEN" || k == "ANTHROPIC_BASE_URL" {
			continue
		}
		out = append(out, kv)
	}
	if dir != "" {
		out = append(out, "CLAUDE_CONFIG_DIR="+dir)
	}
	return out
}

// Run asks claude (bin) for the usage of the login env selects, from the folder cwd.
func Run(ctx context.Context, bin string, env []string, cwd string, now func() time.Time) (Usage, error) {
	cmd := exec.CommandContext(ctx, bin, Args...)
	cmd.Env, cmd.Dir = env, cwd
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		return Usage{}, fmt.Errorf("claude /usage: %w", err)
	}
	var r struct {
		Result   string `json:"result"`
		NumTurns *int   `json:"num_turns"`
		IsError  bool   `json:"is_error"`
	}
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		return Usage{}, fmt.Errorf("claude /usage: not JSON: %w", err)
	}
	// A Claude Code that sends "/usage" to the model instead of answering it itself has
	// num_turns > 0: its text is the model's, not a reading.
	if r.IsError || r.NumTurns == nil || *r.NumTurns != 0 {
		return Usage{}, errors.New("claude /usage: this Claude Code did not answer it itself")
	}
	return Parse(r.Result, now())
}
