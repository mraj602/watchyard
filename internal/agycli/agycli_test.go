package agycli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// fakeAgy writes a fake agy that answers from the fixtures and appends each call to calls.
// usageExit is the exit status of /usage (2 for an API-key login).
func fakeAgy(t *testing.T, usageExit int) (bin, calls string) {
	t.Helper()
	dir := t.TempDir()
	td, _ := filepath.Abs("testdata")
	calls = filepath.Join(dir, "calls")
	usage := "cat " + td + "/usage.json"
	if usageExit != 0 {
		usage = "echo '{\"status\":\"error\"}'; exit " + string(rune('0'+usageExit))
	}
	body := `#!/bin/sh
echo "$*" >> ` + calls + `
case "$*" in
"--version") echo "agy 1.4.2" ;;
"-p /usage --output-format json") ` + usage + ` ;;
"-p /model --output-format json") cat ` + td + `/model.json ;;
"-p /credits --output-format json") cat ` + td + `/credits.json ;;
"models") cat ` + td + `/models.txt ;;
"remote-control status") echo "Remote control instance: not assigned yet" ;;
"sleep") exec sleep 5 ;;
*) echo "unexpected $*" >&2; exit 9 ;;
esac
`
	bin = filepath.Join(dir, "agy")
	if err := os.WriteFile(bin, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, calls
}

func ncalls(t *testing.T, calls string) int {
	b, _ := os.ReadFile(calls)
	return strings.Count(string(b), "\n")
}

func TestParseFixtures(t *testing.T) {
	d, err := CommandData([]byte(fixture(t, "usage.json")))
	if err != nil {
		t.Fatal(err)
	}
	u, err := ParseUsage(d)
	if err != nil || len(u.Groups) != 2 || len(u.Groups[0].Buckets) != 2 {
		t.Fatalf("usage %+v %v", u, err)
	}
	b := u.Groups[0].Buckets[1]
	if u.Groups[0].Name != "Gemini Models" || b.ID != "gemini-5h" || b.Window != "5h" || b.RemainingFraction != 0.99892 ||
		!b.ResetTime.Equal(time.Date(2026, 11, 28, 23, 0, 0, 0, time.UTC)) {
		t.Fatalf("bucket %+v", b)
	}
	d, _ = CommandData([]byte(fixture(t, "model.json")))
	if m, err := ParseModel(d); err != nil || m.ID != "gemini-4-hydrogen-high" || m.Effort != "high" || !m.IsDefault {
		t.Fatalf("model %+v %v", m, err)
	}
	d, _ = CommandData([]byte(fixture(t, "credits.json")))
	if c, err := ParseCredits(d); err != nil || c.Remaining != 0 || c.UpgradeURI == "" {
		t.Fatalf("credits %+v %v", c, err)
	}
	ms := ParseModels(fixture(t, "models.txt"))
	if len(ms) != 4 || ms[0] != (ModelLine{"gemini-4-hydrogen-high", "Gemini 4 Hydrogen (High)"}) || ms[3].ID != "gpt-oss-120b-medium" {
		t.Fatalf("models %+v", ms)
	}
	r, err := ParseRun([]byte(fixture(t, "run.json")))
	if err != nil || r.ConversationID != "conv-1" || r.NumTurns != 2 || r.Usage.TotalTokens != 165 || r.Usage.CacheReadTokens != 40 {
		t.Fatalf("run %+v %v", r, err)
	}
	if _, err := CommandData([]byte(`{"command":{"data":null}}`)); err == nil {
		t.Fatal("null data accepted")
	}
}

func TestParseRemoteControl(t *testing.T) {
	for in, want := range map[string]string{
		"Remote control instance: not assigned yet":                         "",
		"Instance: worker-7f3a\nDaemon: active":                             "worker-7f3a",
		"instance_name = lap-01":                                            "lap-01",
		"Open https://antigravity.google.com/r/abc-123?p=c%2Fx to continue": "abc-123",
		"daemon inactive":                                                   "",
	} {
		if got := ParseRemoteControl(in); got != want {
			t.Errorf("ParseRemoteControl(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUsedPct(t *testing.T) {
	for in, want := range map[float64]float64{1: 0, 0: 100, 0.99892: 0.108, 0.25: 75, -0.5: 100, 1.5: 0} {
		if got := UsedPct(in); got != want {
			t.Errorf("UsedPct(%v) = %v, want %v", in, got, want)
		}
	}
}

func TestEmailFromLogs(t *testing.T) {
	home := t.TempDir()
	dir := LogDir(home)
	if Email(home) != "" {
		t.Fatal("email without logs")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cli.log"), []byte("x applyAuthResult: email=fallback@example.test, authMethod=consumer\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Email(home); got != "fallback@example.test" {
		t.Fatalf("cli.log fallback = %q", got)
	}
	old := filepath.Join(dir, "cli-20261101_000000.log")
	if err := os.WriteFile(old, []byte("applyAuthResult: email=stale@example.test, authMethod=consumer\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	_ = os.Chtimes(old, past, past)
	if err := os.WriteFile(filepath.Join(dir, "cli-20261128_101500.log"), []byte(fixture(t, "cli-log.txt")), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Email(home); got != "me@example.test" {
		t.Fatalf("newest log = %q", got)
	}
	if EmailFromLog("no auth here") != "" {
		t.Fatal("email from nothing")
	}
}

func TestClientCallsAndCache(t *testing.T) {
	bin, calls := fakeAgy(t, 0)
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	cache := t.TempDir()
	c := &Client{Bin: bin, CacheDir: cache, Now: func() time.Time { return now }}
	ctx := context.Background()
	if v := c.Version(ctx); v != "agy 1.4.2" {
		t.Fatalf("version %q", v)
	}
	u, err := c.Usage(ctx)
	if err != nil || len(u.Groups) != 2 {
		t.Fatal(u, err)
	}
	if _, err := c.Usage(ctx); err != nil {
		t.Fatal(err)
	}
	if n := ncalls(t, calls); n != 2 {
		t.Fatalf("memory cache: %d calls", n)
	}
	// A new client within the TTL reads the disk cache.
	c2 := &Client{Bin: bin, CacheDir: cache, Now: func() time.Time { return now.Add(4 * time.Minute) }}
	if _, err := c2.Usage(ctx); err != nil {
		t.Fatal(err)
	}
	if n := ncalls(t, calls); n != 2 {
		t.Fatalf("disk cache: %d calls", n)
	}
	ents, _ := os.ReadDir(cache)
	for _, e := range ents {
		if fi, _ := e.Info(); fi.Mode().Perm() != 0o600 {
			t.Errorf("%s mode %v", e.Name(), fi.Mode())
		}
	}
	// Past the TTL it asks agy again.
	c3 := &Client{Bin: bin, CacheDir: cache, Now: func() time.Time { return now.Add(6 * time.Minute) }}
	if _, err := c3.Usage(ctx); err != nil {
		t.Fatal(err)
	}
	if n := ncalls(t, calls); n != 3 {
		t.Fatalf("after TTL: %d calls", n)
	}
	// A negative TTL never reuses.
	c4 := &Client{Bin: bin, TTL: -1}
	c4.Usage(ctx)
	c4.Usage(ctx)
	if n := ncalls(t, calls); n != 5 {
		t.Fatalf("TTL off: %d calls", n)
	}
	if m, err := c.Model(ctx); err != nil || m.ID != "gemini-4-hydrogen-high" {
		t.Fatal(m, err)
	}
	if cr, err := c.Credits(ctx); err != nil || cr.Remaining != 0 {
		t.Fatal(cr, err)
	}
	if ms, err := c.Models(ctx); err != nil || len(ms) != 4 {
		t.Fatal(ms, err)
	}
	if inst, err := c.RemoteControlInstance(ctx); err != nil || inst != "" {
		t.Fatalf("instance %q %v", inst, err)
	}
	got, _ := os.ReadFile(calls)
	for _, l := range strings.Split(strings.TrimSpace(string(got)), "\n") {
		if strings.HasPrefix(l, "-p ") && !strings.HasPrefix(l, "-p /") {
			t.Errorf("a prompt was run: %q", l)
		}
	}
}

func TestUsageAPIKey(t *testing.T) {
	bin, _ := fakeAgy(t, 2)
	c := &Client{Bin: bin}
	if _, err := c.Usage(context.Background()); !errors.Is(err, ErrAPIKey) || err.Error() != "api-key, no plan quota" {
		t.Fatalf("err %v", err)
	}
}

func TestTimeoutIsNotCached(t *testing.T) {
	bin, calls := fakeAgy(t, 0)
	c := &Client{Bin: bin, Timeout: 200 * time.Millisecond}
	if _, err := c.Run(context.Background(), "sleep"); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err %v", err)
	}
	c.Run(context.Background(), "sleep")
	if n := ncalls(t, calls); n != 2 {
		t.Fatalf("timeout cached: %d calls", n)
	}
	if r, err := c.Run(context.Background(), "bogus"); err != nil || r.Exit != 9 {
		t.Fatalf("exit %+v %v", r, err)
	}
}

func TestLocate(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	home := t.TempDir()
	if _, err := Locate(home); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	p := filepath.Join(home, ".local", "bin", "agy")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755)
	if got, err := Locate(home); err != nil || got != p {
		t.Fatal(got, err)
	}
}
