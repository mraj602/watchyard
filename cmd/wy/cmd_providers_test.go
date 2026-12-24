package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/paths"
	"github.com/mraj602/watchyard/internal/setup/detect/detecttest"
)

// testDirs is a temp config/state/data set for in-process provider tests.
func testDirs(t *testing.T) paths.Dirs {
	return paths.Dirs{Config: paths.Dir{Path: t.TempDir()}, State: paths.Dir{Path: t.TempDir()},
		Data: paths.Dir{Path: t.TempDir()}}
}

// fakeAgyScript is a fake agy answering from the agycli fixtures. It never runs a prompt and
// has no remote-control daemon.
func fakeAgyScript(t *testing.T, dir string) string {
	t.Helper()
	td, err := filepath.Abs("../../internal/agycli/testdata")
	if err != nil {
		t.Fatal(err)
	}
	body := `#!/bin/sh
case "$*" in
"--version") echo "agy 1.4.2" ;;
"-p /usage --output-format json") cat ` + td + `/usage.json ;;
"-p /model --output-format json") cat ` + td + `/model.json ;;
"-p /credits --output-format json") cat ` + td + `/credits.json ;;
"models") cat ` + td + `/models.txt ;;
"remote-control status") echo "Remote control instance: not assigned yet" ;;
*) exit 9 ;;
esac
`
	p := filepath.Join(dir, "agy")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// fakeGrokScript is a fake grok on the shell route (no background service).
func fakeGrokScript(t *testing.T, dir string) string {
	t.Helper()
	body := `#!/bin/sh
case "$*" in
"--version") echo "grok 0.9.0" ;;
"usage --json") echo "Error: grok usage can't show your plan's usage here yet. Run /usage inside grok instead." >&2; exit 1 ;;
"models") printf 'grok-4.7\ngrok-code-1\n' ;;
*) exit 9 ;;
esac
`
	p := filepath.Join(dir, "grok")
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProviderAccountLinesWithAgy(t *testing.T) {
	fakeGrok(t, `echo "Error: no service" >&2; exit 1`)
	bin := fakeAgyScript(t, t.TempDir())
	agyLocate = func(string) (string, error) { return bin, nil }
	var b bytes.Buffer
	providerAccountLines(context.Background(), &b, registerProviders(&setupEnv{dirs: testDirs(t)}, config.Defaults(), nil))
	got := b.String()
	if !strings.Contains(got, "agy        -        (not Claude)") || !strings.Contains(got, "agy.gemini.5h 0%") ||
		!strings.Contains(got, "credits 0") {
		t.Fatalf("lines:\n%s", got)
	}

	// Disabled in config: no agy line.
	cfg, off := config.Defaults(), false
	cfg.Providers = map[string]config.ProviderConfig{"agy": {Enabled: &off}}
	b.Reset()
	providerAccountLines(context.Background(), &b, registerProviders(&setupEnv{dirs: testDirs(t)}, cfg, nil))
	if strings.Contains(b.String(), "agy") {
		t.Fatalf("disabled agy listed:\n%s", b.String())
	}
}

// account list --json stays the bare folder array; --providers wraps the same folders.
func TestAccountListProvidersJSON(t *testing.T) {
	h := detecttest.Laptop(t)
	s := newSetupHome(t, h)
	s.mustWy(t, "setup", "--yes", "--hub", "later")

	plain := s.mustWy(t, "account", "list", "--json")
	if !strings.HasPrefix(plain, "[") {
		t.Fatalf("account list --json is not an array:\n%s", plain)
	}
	var obj map[string]json.RawMessage
	out := s.mustWy(t, "account", "list", "--providers", "--json")
	if err := json.Unmarshal([]byte(out), &obj); err != nil || len(obj) != 2 {
		t.Fatalf("account list --providers --json: %v\n%s", err, out)
	}
	// The folders member is the plain output, re-indented one level.
	var a, b any
	if json.Unmarshal([]byte(plain), &a) != nil || json.Unmarshal(obj["folders"], &b) != nil {
		t.Fatal("bad folders")
	}
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if !bytes.Equal(ja, jb) {
		t.Fatalf("folders differ:\n%s\n%s", ja, jb)
	}
	var reps []struct {
		ID        string `json:"id"`
		Enabled   bool   `json:"enabled"`
		Installed bool   `json:"installed"`
	}
	if err := json.Unmarshal(obj["providers"], &reps); err != nil || len(reps) != 4 ||
		reps[0].ID != "claude" || reps[1].ID != "grok" || reps[2].ID != "agy" || reps[3].ID != "codex" {
		t.Fatalf("providers: %v %+v", err, reps)
	}
	if !reps[0].Installed || reps[1].Installed || reps[2].Installed || reps[3].Installed {
		t.Fatalf("installed: %+v", reps)
	}
	// Text mode without agy or grok: no provider lines.
	if txt := s.mustWy(t, "account", "list"); strings.Contains(txt, "(not Claude)") {
		t.Fatalf("provider lines without agy/grok:\n%s", txt)
	}
}

func TestProvidersCommand(t *testing.T) {
	h := detecttest.Laptop(t)
	s := newSetupHome(t, h)
	s.mustWy(t, "setup", "--yes", "--hub", "later")
	bin := h.Abs(".local/bin")
	fakeAgyScript(t, bin)
	fakeGrokScript(t, bin)

	out := s.mustWy(t, "providers", "--json")
	var reps []map[string]any
	if err := json.Unmarshal([]byte(out), &reps); err != nil || len(reps) != 4 {
		t.Fatalf("providers --json: %v\n%s", err, out)
	}
	if reps[3]["id"] != "codex" || reps[3]["installed"] != false {
		t.Fatalf("codex report: %v", reps[3])
	}
	for i, id := range []string{"claude", "grok", "agy"} {
		if reps[i]["id"] != id || reps[i]["enabled"] != true || reps[i]["installed"] != true {
			t.Fatalf("report %d: %v", i, reps[i])
		}
	}
	agy := reps[2]["accounts"].([]any)[0].(map[string]any)
	if agy["key"] != "default" || agy["open_url"] != "https://antigravity.google.com" {
		t.Fatalf("agy account %v", agy)
	}
	ws := agy["reading"].(map[string]any)["windows"].([]any)
	if len(ws) != 4 || ws[1].(map[string]any)["key"] != "agy.gemini.5h" || ws[1].(map[string]any)["group"] != "Gemini Models" {
		t.Fatalf("agy windows %v", ws)
	}
	gr := reps[1]["accounts"].([]any)[0].(map[string]any)
	if gr["reading"].(map[string]any)["known"] != false {
		t.Fatalf("grok reading %v", gr)
	}

	txt := s.mustWy(t, "providers")
	for _, want := range []string{"claude  installed", "grok    installed", "agy     installed", "agy.gemini.5h 0%",
		"open   https://antigravity.google.com", "gemini-4-hydrogen-high (default)"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("providers text lacks %q:\n%s", want, txt)
		}
	}
	// account list text has the agy and grok lines only behind --providers.
	if txt := s.mustWy(t, "account", "list"); strings.Contains(txt, "(not Claude)") {
		t.Fatalf("provider lines without --providers:\n%s", txt)
	}
	if txt := s.mustWy(t, "account", "list", "--providers"); !strings.Contains(txt, "(not Claude)") {
		t.Fatalf("no provider lines:\n%s", txt)
	}

	// Disabled in config: id only.
	s.mustWy(t, "config", "set", "providers.agy.enabled", "false")
	out = s.mustWy(t, "providers", "--json")
	reps = nil
	if err := json.Unmarshal([]byte(out), &reps); err != nil || reps[2]["enabled"] != false || reps[2]["installed"] != false {
		t.Fatalf("disabled agy: %v\n%s", err, out)
	}
	if _, errOut, code := s.wy(t, "", "providers", "extra"); code != 2 || !strings.Contains(errOut, "usage: wy providers") {
		t.Fatalf("extra arg: %d %s", code, errOut)
	}
}
