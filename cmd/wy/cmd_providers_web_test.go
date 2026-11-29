package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/provider"
)

// webReadingEnv points wy at temp folders and returns the state folder.
func webReadingEnv(t *testing.T, stdin string) string {
	t.Helper()
	state := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("WY_STATE_DIR", state)
	t.Setenv("WY_CONFIG_DIR", t.TempDir())
	t.Setenv("WY_DATA_DIR", t.TempDir())
	os, on := webReadingStdin, webReadingNow
	webReadingStdin = strings.NewReader(stdin)
	webReadingNow = func() time.Time { return time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { webReadingStdin, webReadingNow = os, on })
	return state
}

const goodWebReading = `{"at":"2026-11-29T09:58:00Z","windows":[
 {"key":"grok.web.grok4.2h","label":"grok.com limits · Grok 4 (2h)","span":"2h","used_pct":112.5,"resets_at":"2026-11-29T11:20:00Z","remaining":0,"total":20},
 {"key":"grok.web.imagine","label":"Imagine","span":"","used_pct":null,"resets_at":null,"remaining":3,"total":10}],
 "note":"ok","token":"secret"}`

func TestProvidersWebReading(t *testing.T) {
	big := `{"at":"2026-11-29T09:58:00Z","windows":[],"note":"` + strings.Repeat("x", 17<<10) + `"}`
	cases := []struct {
		name, stdin string
		args        []string
		wantErr     string
		wantFile    bool
	}{
		{"valid", goodWebReading, []string{"--provider", "grok", "--account", "default", "--stdin"}, "", true},
		{"bad provider", goodWebReading, []string{"--provider", "agy", "--account", "default", "--stdin"}, "not supported", false},
		{"bad key shape", goodWebReading, []string{"--provider", "grok", "--account", "../x", "--stdin"}, "bad account key", false},
		{"unknown account", goodWebReading, []string{"--provider", "grok", "--account", "nope", "--stdin"}, "no grok account", false},
		{"no stdin flag", goodWebReading, []string{"--provider", "grok", "--account", "default"}, "usage", false},
		{"oversized", big, []string{"--provider", "grok", "--account", "default", "--stdin"}, "over", false},
		{"non-finite", `{"at":"2026-11-29T09:58:00Z","windows":[{"key":"grok.web.a","used_pct":1e999}]}`, []string{"--provider", "grok", "--account", "default", "--stdin"}, "not the expected JSON", false},
		{"bad window key", `{"at":"2026-11-29T09:58:00Z","windows":[{"key":"claude.five_hour"}]}`, []string{"--provider", "grok", "--account", "default", "--stdin"}, "bad key", false},
		{"missing at", `{"windows":[]}`, []string{"--provider", "grok", "--account", "default", "--stdin"}, "at is missing", false},
		{"too many windows", `{"at":"2026-11-29T09:58:00Z","windows":[` + strings.Repeat(`{"key":"grok.web.a"},`, 16) + `{"key":"grok.web.a"}]}`, []string{"--provider", "grok", "--account", "default", "--stdin"}, "limit is 16", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			state := webReadingEnv(t, c.stdin)
			var o, e bytes.Buffer
			err := runWebReading(c.args, &o, &e)
			if c.wantErr != "" {
				if err == nil && !strings.Contains(e.String(), c.wantErr) {
					t.Fatalf("no error, out %q", o.String())
				}
				if err != nil && !strings.Contains(err.Error()+e.String(), c.wantErr) {
					t.Fatalf("error %v, want %q", err, c.wantErr)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			b, rerr := os.ReadFile(filepath.Join(state, "providers", "web-grok-default.json"))
			if (rerr == nil) != c.wantFile {
				t.Fatalf("file present=%v want %v", rerr == nil, c.wantFile)
			}
			if !c.wantFile {
				return
			}
			fi, _ := os.Stat(filepath.Join(state, "providers", "web-grok-default.json"))
			if fi.Mode().Perm() != 0o600 {
				t.Fatalf("mode %v", fi.Mode())
			}
			got := string(b)
			if strings.Contains(got, "secret") || strings.Contains(got, "112") || !strings.Contains(got, `"used_pct":100`) {
				t.Fatalf("stored: %s", got)
			}
			if !strings.Contains(o.String(), "stored 2") {
				t.Fatalf("confirmation %q", o.String())
			}
		})
	}
}

func TestProvidersWebReadingJSONAndFutureAt(t *testing.T) {
	state := webReadingEnv(t, `{"at":"2030-01-01T00:00:00Z","windows":[]}`)
	var o, e bytes.Buffer
	if err := runWebReading([]string{"--provider", "grok", "--account", "default", "--stdin", "--json"}, &o, &e); err != nil {
		t.Fatal(err)
	}
	if strings.Join(strings.Fields(o.String()), "") != `{"ok":true}` {
		t.Fatalf("out %q", o.String())
	}
	b, _ := os.ReadFile(filepath.Join(state, "providers", "web-grok-default.json"))
	if !strings.Contains(string(b), `"at":"2026-11-29T10:00:00Z"`) {
		t.Fatalf("future at kept: %s", b)
	}
}

// A fresh reading replaces the "unavailable" line of wy account list.
func TestAccountLinesShowWebReading(t *testing.T) {
	fakeGrok(t, `echo "Error: no service" >&2; exit 1`)
	dirs := testDirs(t)
	rd := `{"at":"` + time.Now().Add(-time.Minute).UTC().Format(time.RFC3339) + `","windows":[{"key":"grok.web.grok4.2h","label":"grok.com limits · Grok 4 (2h)","used_pct":12,"resets_at":"` +
		time.Now().Add(80*time.Minute).UTC().Format(time.RFC3339) + `"}]}`
	t.Setenv("WY_STATE_DIR", dirs.State.Path)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("WY_CONFIG_DIR", dirs.Config.Path)
	t.Setenv("WY_DATA_DIR", dirs.Data.Path)
	var o, e bytes.Buffer
	webReadingStdin = strings.NewReader(rd)
	defer func() { webReadingStdin = os.Stdin }()
	if err := runWebReading([]string{"--provider", "grok", "--account", "default", "--stdin"}, &o, &e); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	providerAccountLines(context.Background(), &b, registerProviders(&setupEnv{dirs: dirs}, config.Defaults(), nil))
	if got := b.String(); !strings.Contains(got, "grok.com limits · Grok 4 (2h): 12% used, resets in 1h19m") && !strings.Contains(got, "resets in 1h20m") || strings.Contains(got, "unavailable") {
		t.Fatalf("lines:\n%s", got)
	}
	b.Reset()
	printProviders(&b, gatherProviders(context.Background(), registerProviders(&setupEnv{dirs: dirs}, config.Defaults(), nil), provider.GatherOptions{Usage: true}))
	if !strings.Contains(b.String(), "grok.com limits · Grok 4 (2h): 12% used") {
		t.Fatalf("providers:\n%s", b.String())
	}
}
