package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/claudeusage"
	"github.com/mraj602/watchyard/internal/outbox"
	"github.com/mraj602/watchyard/internal/picker"
)

// A recorded /usage reading is what the picker reads as the account's level.
func TestAppendUsageIsReadByThePicker(t *testing.T) {
	now := time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC)
	dir := filepath.Join(t.TempDir(), "outbox")
	ob := outbox.New(dir)
	ob.NoFsync = true
	err := appendUsage(ob, "m_01JA2W5N0G8H3Q7S2V6X9Y1Z4K", picker.Slot{Folder: "~/.claude-2", Account: "a", Org: "o"},
		claudeusage.Usage{FiveHour: &claudeusage.Window{UsedPct: 12, ResetsAt: now.Add(3 * time.Hour)},
			SevenDay: &claudeusage.Window{UsedPct: 40, ResetsAt: now.Add(48 * time.Hour)}}, now)
	if err != nil {
		t.Fatal(err)
	}
	o, err := picker.ReadOutbox(dir, now.Add(-time.Hour), false)
	got := o.Samples
	if err != nil || len(got) != 1 {
		t.Fatal(err, got)
	}
	s := got[0]
	if s.Account != "a" || s.Org != "o" || s.Slot != "~/.claude-2" || *s.Five != 12 || *s.Seven != 40 ||
		!s.FiveReset.Equal(now.Add(3*time.Hour)) || !s.SevenReset.Equal(now.Add(48*time.Hour)) {
		t.Fatalf("%+v", s)
	}
}

// Only a draining account with a stale reading is read, and once per refreshEvery.
func TestRefreshStaleOnlyDrainingAndOnce(t *testing.T) {
	var started [][]string
	now := time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC)
	e := nextEnv{now: func() time.Time { return now }, spawn: func(a []string) error { started = append(started, a); return nil }}
	e.dirs.State.Path = t.TempDir()
	row := func(folder string, stale, drain bool) picker.Ranked {
		return picker.Ranked{Folder: folder, Email: folder, Stale: stale, Lanes: &picker.LaneView{Drain: &picker.DrainView{On: drain}}}
	}
	ranked := []picker.Ranked{row("~/.claude", true, true), row("~/.claude-2", false, true), row("~/.claude-3", true, false)}
	refreshStale(e, ranked)
	refreshStale(e, ranked)
	if len(started) != 1 || strings.Join(started[0], " ") != "account refresh ~/.claude" {
		t.Fatalf("%v", started)
	}
}

func TestAccountRefreshUnknownAccount(t *testing.T) {
	var out, errw bytes.Buffer
	e := nextEnv{home: t.TempDir(), now: time.Now, getenv: func(string) string { return "" }, stdout: &out, stderr: &errw,
		lookPath: func(string) (string, error) { return "", context.Canceled },
		usage: func(context.Context, string) (claudeusage.Usage, error) {
			t.Fatal("claude run for an unknown account")
			return claudeusage.Usage{}, nil
		}}
	e.dirs.State.Path, e.dirs.Config.Path = t.TempDir(), filepath.Join(t.TempDir(), "config.toml")
	if err := accountRefresh(context.Background(), e, []string{"nobody"}); err == nil || !strings.Contains(errw.String(), "no logged-in account") {
		t.Fatal(err, errw.String())
	}
}
