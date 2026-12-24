package codexcli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fake(t *testing.T) *Client {
	t.Helper()
	bin, err := filepath.Abs("testdata/fake-codex")
	if err != nil {
		t.Fatal(err)
	}
	return &Client{Bin: bin, TTL: -1}
}

func TestInfo(t *testing.T) {
	c := fake(t)
	if v := c.Version(context.Background()); v != "codex-cli 0.180.0" {
		t.Fatalf("version %q", v)
	}
	i, err := c.Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !i.SignedIn || i.Method != MethodChatGPT || i.Email != "me@example.test" || i.UserID != "user-test-1" ||
		i.Plan != "plus" || i.LimitsNote != "" || i.ModelsNote != "" {
		t.Fatalf("info %+v", i)
	}
	if i.Limits == nil || i.Limits.Primary.UsedPercent != 12 || *i.Limits.Secondary.WindowDurationMins != 10080 {
		t.Fatalf("limits %+v", i.Limits)
	}
	if len(i.Models) != 2 || i.Models[0].ID != "model-a" || !i.Models[0].Default || len(i.Models[0].Efforts) != 2 {
		t.Fatalf("models %+v", i.Models)
	}
}

// An API key login has no plan limits, and the text of `login status` (part of the key) is
// not kept anywhere, the cache file included.
func TestInfoAPIKey(t *testing.T) {
	t.Setenv("FAKE_CODEX_LOGIN", "apikey")
	c := fake(t)
	c.TTL, c.CacheDir = time.Minute, t.TempDir()
	i, err := c.Info(context.Background())
	if err != nil || !i.SignedIn || i.Method != MethodAPIKey || i.Limits != nil ||
		!strings.Contains(i.LimitsNote, "chatgpt authentication required") || len(i.Models) != 2 {
		t.Fatalf("info %+v %v", i, err)
	}
	b, err := os.ReadFile(c.cachePath())
	if err != nil || strings.Contains(string(b), "sk-") {
		t.Fatalf("cache: %v %s", err, b)
	}
}

func TestInfoSignedOutStartsNoAppServer(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("FAKE_CODEX_LOGIN", "none")
	t.Setenv("FAKE_CODEX_LOG", log)
	i, err := fake(t).Info(context.Background())
	if err != nil || i.SignedIn {
		t.Fatalf("info %+v %v", i, err)
	}
	if b, _ := os.ReadFile(log); strings.Contains(string(b), "app-server") {
		t.Fatalf("calls: %s", b)
	}
}

// A codex whose app-server says nothing (too old, or hung) still reports the login, with the
// reason as a note, and does not hang.
func TestInfoAppServerSilent(t *testing.T) {
	for name, body := range map[string]string{
		"exits": "#!/bin/sh\n[ \"$1\" = login ] && exit 0\nexit 2\n",
		"hangs": "#!/bin/sh\n[ \"$1\" = login ] && exit 0\nsleep 30\n",
	} {
		bin := filepath.Join(t.TempDir(), "codex")
		if err := os.WriteFile(bin, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		c := &Client{Bin: bin, TTL: -1, Timeout: time.Second}
		start := time.Now()
		i, err := c.Info(context.Background())
		if err != nil || !i.SignedIn || i.Limits != nil || i.LimitsNote == "" || i.ModelsNote == "" {
			t.Fatalf("%s: %+v %v", name, i, err)
		}
		if d := time.Since(start); d > 10*time.Second {
			t.Fatalf("%s: took %s", name, d)
		}
	}
}

// A probe's app-server is left to exit on its own (it writes under CODEX_HOME) and is told
// not to start remote control.
func TestInfoLetsAppServerExit(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("FAKE_CODEX_LOG", log)
	if _, err := fake(t).Info(context.Background()); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(log)
	if err != nil || !strings.Contains(string(b), "app-server exited, remote control disabled=1") {
		t.Fatalf("calls: %q %v", b, err)
	}
}

func TestNoteDropsTheResponseBody(t *testing.T) {
	in := "failed to fetch codex rate limits: GET https://chatgpt.com/x failed: 401 Unauthorized; content-type=application/json; body={\"email\":\"me@example.test\"}"
	if got := oneLine(in); got != "failed to fetch codex rate limits: GET https://chatgpt.com/x failed: 401 Unauthorized" {
		t.Fatalf("note %q", got)
	}
}

func TestParseExec(t *testing.T) {
	f, err := os.Open("testdata/exec.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r, err := ParseExec(f)
	if err != nil || r.Response != "the answer" || r.Turns != 1 || r.Failed || r.ThreadID == "" ||
		r.Usage != (Usage{InputTokens: 100, CachedInputTokens: 40, OutputTokens: 25, ReasoningTokens: 5}) {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = ParseExec(strings.NewReader("noise\n{\"type\":\"error\",\"message\":\"x\"}\n{\"type\":\"turn.failed\",\"error\":{\"message\":\"limit\"}}\n{\"type\":\"turn.comp"))
	if err != nil || !r.Failed || r.Error != "limit" || r.Turns != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err = ParseExec(strings.NewReader("error: unexpected argument\n")); err != ErrNoEvents {
		t.Fatalf("err %v", err)
	}
}
