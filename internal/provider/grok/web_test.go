package grok

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/provider"
)

func TestUsageMergesWebReading(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	reset := now.Add(80 * time.Minute)
	pct, rem, tot := 12.0, int64(8), int64(10)
	good := func(at time.Time, used *float64) WebReading {
		return WebReading{At: at, Windows: []WebWindow{{Key: "grok.web.grok4.2h", Label: "grok.com limits · Grok 4 (2h)",
			Span: "2h", UsedPct: used, ResetsAt: &reset, Remaining: &rem, Total: &tot}}}
	}
	noService := `echo "Error: no plan here" >&2; exit 1`
	cliPlan := `echo '{"plan":"SuperGrok"}'`
	cases := []struct {
		name      string
		rd        *WebReading
		corrupt   bool
		usageBody string
		known     bool
		source    string
		nWindows  int
		note      string
	}{
		{"fresh", ptr(good(now.Add(-5*time.Minute), &pct)), false, noService, true, provider.SourceWeb, 3, "no plan"},
		{"fresh without pct", ptr(good(now.Add(-5*time.Minute), nil)), false, noService, false, provider.SourceLocalSession, 3, "no plan"},
		{"stale", ptr(good(now.Add(-2*time.Hour), &pct)), false, noService, false, provider.SourceLocalSession, 2, "no plan"},
		{"corrupt", nil, true, noService, false, provider.SourceLocalSession, 2, "no plan"},
		{"missing", nil, false, noService, false, provider.SourceLocalSession, 2, "no plan"},
		{"with cli plan", ptr(good(now.Add(-time.Minute), &pct)), false, cliPlan, true, provider.SourceCLIUsage, 3, "not parsed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			switch {
			case c.corrupt:
				os.WriteFile(WebPath(dir, "default"), []byte("{not json"), 0o600)
			case c.rd != nil:
				if err := WriteWebReading(dir, "default", *c.rd); err != nil {
					t.Fatal(err)
				}
			}
			p := &Provider{Home: t.TempDir(), Bin: fakeGrok(t, c.usageBody), State: t.TempDir(), WebDir: dir,
				Now: func() time.Time { return now }}
			r, err := p.Usage(context.Background(), provider.Account{Key: "default"})
			if err != nil {
				t.Fatal(err)
			}
			if r.Known != c.known || r.Source != c.source || len(r.Windows) != c.nWindows || !strings.Contains(r.Note, c.note) {
				t.Fatalf("reading %+v", r)
			}
			if c.nWindows == 3 {
				w := r.Windows[0]
				if w.Key != "grok.web.grok4.2h" || w.Estimate || w.Label == "" || *w.Remaining != 8 || r.Windows[1].Key != "grok.local.5h" {
					t.Fatalf("windows %+v", r.Windows)
				}
			}
			if c.name == "fresh" {
				line := p.AccountLine(r)
				if line != "grok.com limits · Grok 4 (2h): 12% used, 8 of 10 left, resets in 1h20m" {
					t.Fatalf("line %q", line)
				}
				if s := provider.Summary(&r); !strings.Contains(s, "grok.com limits · Grok 4 (2h): 12% used") {
					t.Fatalf("summary %q", s)
				}
			}
			if c.name == "with cli plan" {
				if line := p.AccountLine(r); !strings.HasPrefix(line, "plan ") || !strings.Contains(line, "; grok.com limits") {
					t.Fatalf("line %q", line)
				}
			}
			if c.name == "stale" && p.AccountLine(r) != UnavailableLine {
				t.Fatal("stale reading shown")
			}
		})
	}
}

// A stale reading adds its age as the note only when there is no other note.
func TestMergeWebStaleNote(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	if err := WriteWebReading(dir, "default", WebReading{At: now.Add(-2 * time.Hour), Windows: []WebWindow{{Key: "grok.web.a", UsedPct: ptr(5.0)}}}); err != nil {
		t.Fatal(err)
	}
	p := &Provider{WebDir: dir}
	r := provider.Reading{At: now, Windows: []provider.Window{}}
	p.mergeWeb(&r, "default")
	if r.Note != "grok.com limits last read 2h ago" || r.Known || len(r.Windows) != 0 {
		t.Fatalf("%+v", r)
	}
	r = provider.Reading{At: now, Note: "other"}
	p.mergeWeb(&r, "default")
	if r.Note != "other" {
		t.Fatalf("%+v", r)
	}
}

func ptr[T any](v T) *T { return &v }

func TestParseWebReadingClampAndLimits(t *testing.T) {
	rd, err := ParseWebReading(strings.NewReader(`{"at":"2026-11-29T09:00:00+02:00","windows":[{"key":"grok.web.a","used_pct":-4},{"key":"grok.web.b","used_pct":250}]}`))
	if err != nil || *rd.Windows[0].UsedPct != 0 || *rd.Windows[1].UsedPct != 100 || rd.At.Hour() != 7 {
		t.Fatalf("%+v %v", rd, err)
	}
	for _, bad := range []string{`{"at":"2026-11-29T09:00:00Z","windows":[{"key":"grok.web.A"}]}`,
		`{"at":"2026-11-29T09:00:00Z","windows":[{"key":"grok.web.a","label":"` + strings.Repeat("x", 81) + `"}]}`,
		`{"at":"2026-11-29T09:00:00Z","windows":[{"key":"grok.web.a","remaining":-1}]}`,
		`{"at":"2026-11-29T09:00:00Z","windows":[{"key":"grok.web.a","remaining":1.5}]}`,
		`{"at":"2026-11-29T09:00:00Z","note":"` + strings.Repeat("x", 201) + `"}`} {
		if _, err := ParseWebReading(strings.NewReader(bad)); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	if !ValidWebAccount("grok-1") || ValidWebAccount("a/b") || ValidWebAccount("") || ValidWebAccount(strings.Repeat("a", 41)) {
		t.Fatal("account pattern")
	}
	if filepath.Base(WebPath("/x", "k")) != "web-grok-k.json" {
		t.Fatal("path")
	}
}
