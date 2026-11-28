package hook

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/jobs"
)

func writeHookConfig(t *testing.T, sb *sandbox, body string) {
	t.Helper()
	cfg := filepath.Join(sb.home, "wy", "config")
	if err := os.MkdirAll(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "config.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func seedJudged(t *testing.T, sb *sandbox, provider, kind string, n int) {
	t.Helper()
	st := jobs.Open(sb.state())
	for i := 0; i < n; i++ {
		at := time.Now().Add(-time.Duration(i+1) * time.Hour)
		o, err := st.Record(jobs.Outcome{RecordID: jobs.NewID(at), Provider: provider, Model: "m1",
			TaskKind: kind, Source: jobs.SourceBench, StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.AddVerdict(o.RecordID, jobs.VerdictEntry{By: jobs.ByTest, Verdict: jobs.Pass, At: at}); err != nil {
			t.Fatal(err)
		}
	}
}

func additionalContext(t *testing.T, out string) string {
	t.Helper()
	if out == "" {
		return ""
	}
	var v struct {
		HookSpecificOutput struct {
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("hook output %q: %v", out, err)
	}
	return v.HookSpecificOutput.AdditionalContext
}

func TestProvidersLineOnByDefault(t *testing.T) {
	sb := newSandbox(t)
	seedJudged(t, sb, "grok", "bounded-fix", 3)
	start := `{"session_id":"sess-pl0","hook_event_name":"SessionStart","source":"startup"}`
	text := additionalContext(t, sb.context([]string{"SessionStart"}, start))
	if !strings.Contains(text, "Providers on this machine: claude, grok, agy.") || !strings.Contains(text, "`wy fit`") {
		t.Fatalf("default line missing or without the pointer: %q", text)
	}
	if strings.Count(text, "\n") != 0 || len(text) > 400 {
		t.Errorf("line is not short: %d bytes, %q", len(text), text)
	}
	writeHookConfig(t, sb, "[hook]\nproviders_line = false\n")
	if out := sb.context([]string{"SessionStart"}, start); strings.Contains(additionalContext(t, out), "Providers on this machine") {
		t.Fatalf("providers line present while turned off: %q", out)
	}
}

func TestProvidersLineOn(t *testing.T) {
	sb := newSandbox(t)
	start := `{"session_id":"sess-pl1","hook_event_name":"SessionStart","source":"startup"}`
	writeHookConfig(t, sb, "[hook]\nproviders_line = true\n")
	seedJudged(t, sb, "grok", "bounded-fix", 3)
	text := additionalContext(t, sb.context([]string{"SessionStart"}, start))
	if !strings.Contains(text, "Providers on this machine: claude, grok, agy.") {
		t.Fatalf("no providers: %q", text)
	}
	if !strings.Contains(text, "bounded-fix: grok n=3") {
		t.Errorf("no per-kind fact (under min_samples shows no rate): %q", text)
	}
	if strings.Count(text, "\n") != 0 {
		t.Errorf("more than one line: %q", text)
	}

	writeHookConfig(t, sb, "[hook]\nproviders_line = true\n[tasks]\nmin_samples = 2\n")
	text = additionalContext(t, sb.context([]string{"SessionStart"}, start))
	if !strings.Contains(text, "bounded-fix: grok 1.00 n=3") {
		t.Errorf("rate missing at min_samples: %q", text)
	}

	writeHookConfig(t, sb, "[hook]\nproviders_line = true\n[providers.grok]\nenabled = false\n[providers.agy]\nenabled = false\n")
	if out := sb.context([]string{"SessionStart"}, start); out != "" {
		t.Errorf("one provider enabled still printed %q", out)
	}
}
