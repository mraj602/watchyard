package claude

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/picker"
	"github.com/mraj602/watchyard/internal/provider"
	"github.com/mraj602/watchyard/internal/setup/model"
)

func f64(v float64) *float64 { return &v }

func TestFromSamples(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	reset := now.Add(2 * time.Hour)
	ss := []picker.LocalSample{
		{At: now.Add(-3 * time.Hour), Slot: "~/.claude-2", Five: f64(10)},
		{At: now.Add(-2 * time.Hour), Slot: "~/.claude-2", Account: "seat-2", Five: f64(20), Seven: f64(30), FiveReset: &reset},
		{At: now.Add(-1 * time.Hour), Slot: "~/.claude-3", Account: "seat-3", Five: f64(90)},
		// Same seat, other folder: still this seat's reading.
		{At: now.Add(-30 * time.Minute), Slot: "~/.claude-9", Account: "seat-2", Seven: f64(31)},
	}
	r := FromSamples(provider.Account{Key: "~/.claude-2", UserID: "seat-2"}, ss, now)
	if !r.Known || !r.At.Equal(now.Add(-30*time.Minute)) || len(r.Windows) != 1 || r.Windows[0].Key != "seven_day" || *r.Windows[0].UsedPct != 31 {
		t.Fatalf("%+v", r)
	}
	// Seat unknown: by folder.
	r = FromSamples(provider.Account{Key: "~/.claude-2"}, ss[:2], now)
	if !r.Known || len(r.Windows) != 2 || r.Windows[0].Key != "five_hour" || r.Windows[0].Span != "5h" || *r.Windows[0].UsedPct != 20 ||
		!r.Windows[0].ResetsAt.Equal(reset) || r.Source != provider.SourceStatusline {
		t.Fatalf("%+v", r)
	}
	r = FromSamples(provider.Account{Key: "~/.claude-5"}, ss, now)
	if r.Known || r.Note != NoSample || len(r.Windows) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestAccountsAndLinks(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, ".claude.json")
	if err := os.WriteFile(state, []byte(`{"oauthAccount":{"accountUuid":"seat-2","organizationUuid":"org","emailAddress":"a@example.test"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p := &Provider{Bin: "/x/claude", StateDir: t.TempDir(), Version: func(context.Context, string) string { return "2.1.0" },
		Folders: func(context.Context) ([]model.Folder, error) {
			return []model.Folder{
				{Folder: "~/.claude", Default: true, Dir: "/h/.claude", LoggedIn: true, Email: "me@example.test"},
				{Folder: "~/.claude-2", Dir: dir, StateFile: state, LoggedIn: true, Label: "work", Colour: "#112233"},
				{Folder: "~/.claude-3", Dir: "/h/.claude-3", AuthError: "token expired"},
				{Folder: "~/.claude-4", New: true},
			}, nil
		},
		Labels: map[string]string{"~/.claude-3": "spare"}, Colours: map[string]string{"~/.claude-2": "#445566"}}
	ctx := context.Background()
	if in, ok := p.Detect(ctx); !ok || in.Version != "2.1.0" {
		t.Fatal(in, ok)
	}
	as, err := p.Accounts(ctx)
	if err != nil || len(as) != 3 {
		t.Fatalf("%+v %v", as, err)
	}
	if as[0].Label != "claude" || as[0].Env != nil || as[0].Email != "me@example.test" {
		t.Fatalf("default %+v", as[0])
	}
	if as[1].Label != "work" || as[1].Colour != "#445566" || as[1].UserID != "seat-2" || as[1].Env[0] != "CLAUDE_CONFIG_DIR="+dir {
		t.Fatalf("claude-2 %+v", as[1])
	}
	if as[2].Label != "spare" || as[2].SignedIn || as[2].AuthNote != "token expired" {
		t.Fatalf("claude-3 %+v", as[2])
	}
	r, err := p.Usage(ctx, as[1])
	if err != nil || r.Known || r.Note != NoSample {
		t.Fatalf("empty outbox %+v %v", r, err)
	}
	if p.OpenURL(as[0], "") != DefaultOpenURL || p.OpenURL(as[0], "https://claude.ai/code/x") != "https://claude.ai/code/x" || p.OpenURL(as[0], "sess") != "" {
		t.Fatal("links")
	}
	if ms, _ := p.Models(ctx, as[0]); len(ms) != 3 {
		t.Fatal(ms)
	}
	if (&Provider{}).ID() != provider.Claude {
		t.Fatal("id")
	}
	if _, ok := (&Provider{}).Detect(ctx); ok {
		t.Fatal("no bin detected")
	}
}
