package bench

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLoadTaskErrors(t *testing.T) {
	const base = "sample"
	std := map[string]string{
		"prompt.md": "Fix the bug.\n",
		"check.sh":  "#!/bin/sh\nexit 0\n",
	}
	remote := "repo = \"https://example.com/r.git\"\n"

	tests := []struct {
		name      string
		base      string
		doc       string
		skipDoc   bool
		files     map[string]string
		noStd     bool
		repo      string // dir, file, or empty
		want      []string
		notExist  bool
		noMissing bool // error must not be a missing file
	}{
		{
			name:     "missing task.toml",
			skipDoc:  true,
			noStd:    true,
			want:     []string{"task.toml"},
			notExist: true,
		},
		{
			name: "bad toml",
			doc:  "name = \n",
			want: []string{"toml"},
		},
		{
			name: "unknown key",
			doc:  "name = \"sample\"\nkind = \"bounded-fix\"\n" + remote + "nope = 1\nalso = 2\n",
			want: []string{"unknown keys", "nope", "also"},
		},
		{
			name: "typo is unknown",
			doc:  "name = \"sample\"\nkind = \"bounded-fix\"\n" + remote + "est_cost = 1\n",
			want: []string{"unknown keys", "est_cost"},
		},
		{
			name: "unknown table",
			doc:  "name = \"sample\"\nkind = \"bounded-fix\"\n" + remote + "[extra]\nx = 1\n",
			want: []string{"unknown", "extra"},
		},
		{
			name:  "name missing",
			doc:   "kind = \"bounded-fix\"\n" + remote,
			noStd: true,
			want:  []string{"name", "required"},
		},
		{
			name:  "name empty",
			doc:   "name = \"\"\nkind = \"bounded-fix\"\n",
			noStd: true,
			want:  []string{"name", "required"},
		},
		{
			name: "name mismatch",
			doc:  "name = \"other\"\nkind = \"bounded-fix\"\n",
			want: []string{"name", "other", "sample"},
		},
		{
			name:  "kind missing",
			doc:   "name = \"sample\"\n",
			noStd: true,
			want:  []string{"kind", "required"},
		},
		{
			name: "kind empty",
			doc:  "name = \"sample\"\nkind = \"\"\n",
			want: []string{"kind", "required"},
		},
		{
			name: "prompt missing",
			files: map[string]string{
				"check.sh": "#!/bin/sh\n",
			},
			noStd:    true,
			want:     []string{"prompt"},
			notExist: true,
			doc:      "name = \"sample\"\nkind = \"bounded-fix\"\n" + remote,
		},
		{
			name: "prompt empty",
			files: map[string]string{
				"prompt.md": "\n",
				"check.sh":  "#!/bin/sh\n",
			},
			noStd: true,
			want:  []string{"prompt", "empty"},
			doc:   "name = \"sample\"\nkind = \"bounded-fix\"\n" + remote,
		},
		{
			name: "prompt whitespace",
			files: map[string]string{
				"prompt.md": " \n\t\n",
				"check.sh":  "#!/bin/sh\n",
			},
			noStd: true,
			want:  []string{"prompt", "empty"},
			doc:   "name = \"sample\"\nkind = \"bounded-fix\"\n" + remote,
		},
		{
			name: "timeout bad",
			doc:  "name = \"sample\"\nkind = \"bounded-fix\"\n" + remote + "timeout = \"nope\"\n",
			want: []string{"timeout"},
		},
		{
			name: "timeout bare number",
			doc:  "name = \"sample\"\nkind = \"bounded-fix\"\n" + remote + "timeout = \"10\"\n",
			want: []string{"timeout"},
		},
		{
			name: "timeout zero",
			doc:  "name = \"sample\"\nkind = \"bounded-fix\"\n" + remote + "timeout = \"0s\"\n",
			want: []string{"timeout", "must be > 0"},
		},
		{
			name: "timeout negative",
			doc:  "name = \"sample\"\nkind = \"bounded-fix\"\n" + remote + "timeout = \"-1m\"\n",
			want: []string{"timeout", "must be > 0"},
		},
		{
			name: "timeout over 2h",
			doc:  "name = \"sample\"\nkind = \"bounded-fix\"\n" + remote + "timeout = \"2h1ns\"\n",
			want: []string{"timeout", "2h"},
		},
		{
			name: "timeout 3h",
			doc:  "name = \"sample\"\nkind = \"bounded-fix\"\n" + remote + "timeout = \"3h\"\n",
			want: []string{"timeout"},
		},
		{
			name:      "check absolute",
			doc:       "name = \"sample\"\nkind = \"bounded-fix\"\n" + remote + "check = \"/etc/passwd\"\n",
			want:      []string{"check", "escapes"},
			noMissing: true,
		},
		{
			name:      "check parent",
			doc:       "name = \"sample\"\nkind = \"bounded-fix\"\n" + remote + "check = \"../check.sh\"\n",
			want:      []string{"check", "escapes"},
			noMissing: true,
		},
		{
			name:      "check nested parent",
			doc:       "name = \"sample\"\nkind = \"bounded-fix\"\n" + remote + "check = \"sub/../../check.sh\"\n",
			want:      []string{"check", "escapes"},
			noMissing: true,
		},
		{
			name: "check dotdot in name",
			files: map[string]string{
				"foo..bar.sh": "#!/bin/sh\n",
			},
			doc:       "name = \"sample\"\nkind = \"bounded-fix\"\n" + remote + "check = \"foo..bar.sh\"\n",
			want:      []string{"check", "escapes"},
			noMissing: true,
		},
		{
			name:     "check missing",
			doc:      "name = \"sample\"\nkind = \"bounded-fix\"\n" + remote + "check = \"./missing.sh\"\n",
			want:     []string{"check"},
			notExist: true,
		},
		{
			name: "est negative",
			doc:  "name = \"sample\"\nkind = \"bounded-fix\"\n" + remote + "est_cost_usd = -0.01\n",
			want: []string{"est_cost_usd"},
		},
		{
			name: "est tiny negative",
			doc:  "name = \"sample\"\nkind = \"bounded-fix\"\n" + remote + "est_cost_usd = -1e-12\n",
			want: []string{"est_cost_usd"},
		},
		{
			name: "commit without repo",
			doc:  "name = \"sample\"\nkind = \"bounded-fix\"\nrepo = \"\"\ncommit = \"abc\"\n",
			repo: "dir",
			want: []string{"commit"},
		},
		{
			name: "commit without repo and no fixture",
			doc:  "name = \"sample\"\nkind = \"bounded-fix\"\ncommit = \"abc\"\n",
			want: []string{"commit"},
		},
		{
			name:     "fixture missing",
			doc:      "name = \"sample\"\nkind = \"bounded-fix\"\nrepo = \"\"\ncommit = \"\"\n",
			want:     []string{"repo"},
			notExist: true,
		},
		{
			name: "fixture is a file",
			doc:  "name = \"sample\"\nkind = \"bounded-fix\"\n",
			repo: "file",
			want: []string{"repo", "directory"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			b := tc.base
			if b == "" {
				b = base
			}
			files := tc.files
			if !tc.noStd {
				merged := map[string]string{}
				for k, v := range std {
					merged[k] = v
				}
				for k, v := range tc.files {
					merged[k] = v
				}
				files = merged
			}
			dir := plantTask(t, root, b, tc.doc, tc.skipDoc, files, tc.repo)
			got, err := LoadTask(dir)
			if err == nil {
				t.Fatalf("want error containing %q", tc.want)
			}
			if got != (Task{}) {
				t.Fatalf("got %+v on error", got)
			}
			msg := err.Error()
			if !strings.Contains(msg, b) {
				t.Fatalf("error %q does not name task %s", msg, b)
			}
			for _, sub := range tc.want {
				if !strings.Contains(msg, sub) {
					t.Fatalf("error %q, want substring %q", msg, sub)
				}
			}
			if tc.notExist && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("error %v, want a missing file", err)
			}
			if tc.noMissing && errors.Is(err, os.ErrNotExist) {
				t.Fatalf("error %v, want a path rejection", err)
			}
		})
	}
}

func TestLoadTaskDefaults(t *testing.T) {
	root := t.TempDir()
	const base = "sample"
	dir := plantTask(t, root, base, "name = \"sample\"\nkind = \"bounded-fix\"\n", false, map[string]string{
		"prompt.md": "Fix the bug.\n",
		"check.sh":  "#!/bin/sh\nexit 0\n",
	}, "dir")

	got, err := LoadTask(dir)
	if err != nil {
		t.Fatal(err)
	}
	absPrompt, err := filepath.Abs(filepath.Join(dir, "prompt.md"))
	if err != nil {
		t.Fatal(err)
	}
	want := Task{
		Name:       base,
		Kind:       "bounded-fix",
		Dir:        dir,
		Prompt:     absPrompt,
		PromptText: "Fix the bug.\n",
		Timeout:    10 * time.Minute,
		Check:      "./check.sh",
		Fixture:    true,
	}
	if got != want {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	if !filepath.IsAbs(got.Prompt) {
		t.Fatalf("prompt %q is not absolute", got.Prompt)
	}
}

func TestLoadTaskExplicit(t *testing.T) {
	root := t.TempDir()
	const base = "sample"
	const body = "  keep  spaces \n\n"
	dir := plantTask(t, root, base, `
name = "sample"
kind = "bounded-fix"
prompt = "notes/p.md"
repo = "https://example.com/r.git"
commit = "abc123"
timeout = "2h"
check = "nested/check.sh"
est_cost_usd = 1.25
example = true
`, false, map[string]string{
		"notes/p.md":      body,
		"nested/check.sh": "#!/bin/sh\n",
		"repo/ignored":    "present, but repo is set\n",
	}, "dir")

	got, err := LoadTask(dir)
	if err != nil {
		t.Fatal(err)
	}
	absPrompt, err := filepath.Abs(filepath.Join(dir, "notes/p.md"))
	if err != nil {
		t.Fatal(err)
	}
	want := Task{
		Name:       base,
		Kind:       "bounded-fix",
		Dir:        dir,
		Prompt:     absPrompt,
		PromptText: body,
		Repo:       "https://example.com/r.git",
		Commit:     "abc123",
		Timeout:    2 * time.Hour,
		Check:      "nested/check.sh",
		EstCostUSD: 1.25,
		Example:    true,
		Fixture:    false,
	}
	if got != want {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestLoadTaskEmptyDefaultsAndEdges(t *testing.T) {
	root := t.TempDir()
	const base = "sample"
	dir := plantTask(t, root, base, `
name = "sample"
kind = "k"
prompt = ""
timeout = ""
check = ""
est_cost_usd = 0
repo = "git@github.com:org/repo.git"
`, false, map[string]string{
		"prompt.md": "x\n",
		"check.sh":  "#!/bin/sh\n",
	}, "")
	got, err := LoadTask(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Timeout != 10*time.Minute || got.Check != "./check.sh" || got.EstCostUSD != 0 || got.Example || got.Fixture {
		t.Fatalf("defaults: %+v", got)
	}
	if !strings.HasSuffix(got.Prompt, string(filepath.Separator)+"prompt.md") || got.PromptText != "x\n" {
		t.Fatalf("prompt: %+v", got)
	}

	// Non-dyadic cost round-trips through TOML.
	dir2 := plantTask(t, root, "tenths", "name = \"tenths\"\nkind = \"k\"\nrepo = \"r\"\nest_cost_usd = 0.1\n", false, map[string]string{
		"prompt.md": "x\n",
		"check.sh":  "#!/bin/sh\n",
	}, "")
	got, err = LoadTask(dir2)
	if err != nil {
		t.Fatal(err)
	}
	want, err := strconv.ParseFloat("0.1", 64)
	if err != nil {
		t.Fatal(err)
	}
	if got.EstCostUSD != want {
		t.Fatalf("est %v want %v", got.EstCostUSD, want)
	}

	// Exactly 2h is allowed. 1ms is allowed. check.sh without "./" is stored as written.
	dir3 := plantTask(t, root, "bounds", `
name = "bounds"
kind = "k"
repo = "r"
timeout = "7200s"
check = "check.sh"
`, false, map[string]string{
		"prompt.md": "x\n",
		"check.sh":  "#!/bin/sh\n",
	}, "")
	got, err = LoadTask(dir3)
	if err != nil {
		t.Fatal(err)
	}
	if got.Timeout != 2*time.Hour || got.Check != "check.sh" || got.Fixture {
		t.Fatalf("bounds: %+v", got)
	}
}

func TestLoadTaskAbsolutePrompt(t *testing.T) {
	root := t.TempDir()
	const base = "sample"
	promptPath := filepath.Join(root, "outside.md")
	if err := os.WriteFile(promptPath, []byte("outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc := "name = \"sample\"\nkind = \"k\"\nrepo = \"r\"\nprompt = " + strconv.Quote(promptPath) + "\n"
	dir := plantTask(t, root, base, doc, false, map[string]string{
		"check.sh": "#!/bin/sh\n",
	}, "")
	got, err := LoadTask(dir)
	if err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(promptPath)
	if err != nil {
		t.Fatal(err)
	}
	if got.Prompt != abs || got.PromptText != "outside\n" {
		t.Fatalf("prompt %q %q", got.Prompt, got.PromptText)
	}
}

func TestLoadSuiteErrors(t *testing.T) {
	tests := []struct {
		name     string
		doc      string
		skipDoc  bool
		tasks    []suiteTask
		want     []string
		notExist bool
	}{
		{
			name:     "missing suite.toml",
			skipDoc:  true,
			want:     []string{"suite"},
			notExist: true,
		},
		{
			name: "bad toml",
			doc:  "tasks = [\n",
			want: []string{"suite"},
		},
		{
			name: "unknown key",
			doc:  "spend_cap = 1\ntasks = []\n",
			want: []string{"suite", "unknown keys", "spend_cap"},
		},
		{
			name: "unknown extra",
			doc:  "spend_cap_usd = 1\nhello = true\ntasks = []\n",
			want: []string{"unknown keys", "hello"},
		},
		{
			name: "negative cap",
			doc:  "spend_cap_usd = -0.01\ntasks = []\n",
			want: []string{"suite", "spend_cap_usd"},
		},
		{
			name: "negative integer cap",
			doc:  "spend_cap_usd = -1\n",
			want: []string{"spend_cap_usd"},
		},
		{
			name: "tasks wrong type",
			doc:  "tasks = \"a\"\n",
			want: []string{"suite"},
		},
		{
			name: "duplicate list",
			doc:  "tasks = [\"a\", \"a\"]\n",
			tasks: []suiteTask{
				{name: "a", doc: "name = \"a\"\nkind = \"k\"\nrepo = \"r\"\n"},
			},
			want: []string{"suite", "tasks", "duplicate", "a"},
		},
		{
			name: "duplicate across paths",
			doc:  "tasks = [\"a\", \"sub/a\"]\n",
			tasks: []suiteTask{
				{name: "a", doc: "name = \"a\"\nkind = \"k\"\nrepo = \"r\"\n"},
				{name: "sub/a", doc: "name = \"a\"\nkind = \"k\"\nrepo = \"r\"\n"},
			},
			want: []string{"duplicate", "a"},
		},
		{
			name:     "missing task dir",
			doc:      "tasks = [\"gone\"]\n",
			want:     []string{"gone"},
			notExist: true,
		},
		{
			name: "bad task field",
			doc:  "tasks = [\"a\"]\n",
			tasks: []suiteTask{
				{name: "a", doc: "name = \"a\"\n"},
			},
			want: []string{"task a", "kind"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if !tc.skipDoc {
				if err := os.WriteFile(filepath.Join(dir, "suite.toml"), []byte(tc.doc), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			for _, task := range tc.tasks {
				plantTask(t, dir, task.name, task.doc, false, map[string]string{
					"prompt.md": "x\n",
					"check.sh":  "#!/bin/sh\n",
				}, "")
			}
			got, err := LoadSuite(dir)
			if err == nil {
				t.Fatalf("want error containing %q, got suite %+v", tc.want, got)
			}
			if got != nil {
				t.Fatalf("got suite %+v on error", got)
			}
			msg := err.Error()
			for _, sub := range tc.want {
				if !strings.Contains(msg, sub) {
					t.Fatalf("error %q, want substring %q", msg, sub)
				}
			}
			if tc.notExist && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("error %v, want a missing file", err)
			}
		})
	}
}

type suiteTask struct {
	name string
	doc  string
}

func TestLoadSuiteCapsAndTasks(t *testing.T) {
	tests := []struct {
		name string
		doc  string
		cap  float64
	}{
		{name: "omitted", doc: "tasks = []\n", cap: DefaultSpendCapUSD},
		{name: "zero", doc: "spend_cap_usd = 0\ntasks = []\n", cap: DefaultSpendCapUSD},
		{name: "zero float", doc: "spend_cap_usd = 0.0\ntasks = []\n", cap: DefaultSpendCapUSD},
		{name: "comments only", doc: "# nothing enabled\n", cap: DefaultSpendCapUSD},
		{name: "set", doc: "spend_cap_usd = 1.5\ntasks = []\n", cap: 1.5},
		{name: "integer", doc: "spend_cap_usd = 4\ntasks = []\n", cap: 4},
		{name: "explicit default", doc: "spend_cap_usd = 5.0\ntasks = []\n", cap: 5},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			// A task directory that is not listed must be ignored.
			plantTask(t, dir, "skipped", "name = \"skipped\"\nkind = \"k\"\nrepo = \"r\"\n", false, map[string]string{
				"prompt.md": "x\n",
				"check.sh":  "#!/bin/sh\n",
			}, "")
			if err := os.WriteFile(filepath.Join(dir, "suite.toml"), []byte(tc.doc), 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := LoadSuite(dir)
			if err != nil {
				t.Fatal(err)
			}
			if got.Dir != dir || got.SpendCapUSD != tc.cap || len(got.Tasks) != 0 {
				t.Fatalf("got dir %q cap %v tasks %d", got.Dir, got.SpendCapUSD, len(got.Tasks))
			}
		})
	}
}

func TestLoadSuiteOrder(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"b", "a", "c"} {
		plantTask(t, dir, name, "name = \""+name+"\"\nkind = \"k\"\nrepo = \"https://example.com/"+name+".git\"\ncommit = \"c-"+name+"\"\nest_cost_usd = 0.25\nexample = true\ntimeout = \"90s\"\ncheck = \"check.sh\"\n", false, map[string]string{
			"prompt.md": "do " + name + "\n",
			"check.sh":  "#!/bin/sh\n",
		}, "dir")
	}
	doc := "spend_cap_usd = 2.5\ntasks = [\"b\", \"a\"]\n"
	if err := os.WriteFile(filepath.Join(dir, "suite.toml"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LoadSuite(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.SpendCapUSD != 2.5 || len(got.Tasks) != 2 || got.Tasks[0].Name != "b" || got.Tasks[1].Name != "a" {
		t.Fatalf("suite %+v", got)
	}
	task := got.Tasks[0]
	abs, err := filepath.Abs(filepath.Join(dir, "b", "prompt.md"))
	if err != nil {
		t.Fatal(err)
	}
	if task.Dir != filepath.Join(dir, "b") || task.Kind != "k" || task.Prompt != abs || task.PromptText != "do b\n" ||
		task.Repo != "https://example.com/b.git" || task.Commit != "c-b" || task.Timeout != 90*time.Second ||
		task.Check != "check.sh" || task.EstCostUSD != 0.25 || !task.Example || task.Fixture {
		t.Fatalf("task %+v", task)
	}
}

func TestLoadExampleSuite(t *testing.T) {
	dir := "../../examples/bench"
	got, err := LoadSuite(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.SpendCapUSD != 5.0 || len(got.Tasks) != 0 {
		t.Fatalf("cap %v tasks %d", got.SpendCapUSD, len(got.Tasks))
	}
	if got.SpendCapUSD != DefaultSpendCapUSD {
		t.Fatalf("cap %v", got.SpendCapUSD)
	}
	if got.Dir != dir {
		t.Fatalf("dir %q", got.Dir)
	}
}

func TestLoadExampleTask(t *testing.T) {
	dir := "../../examples/bench/example-off-by-one"
	got, err := LoadTask(dir)
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(dir, "prompt.md"))
	if err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(filepath.Join(dir, "prompt.md"))
	if err != nil {
		t.Fatal(err)
	}
	est, err := strconv.ParseFloat("0.10", 64)
	if err != nil {
		t.Fatal(err)
	}
	want := Task{
		Name:       "example-off-by-one",
		Kind:       "bounded-fix",
		Dir:        dir,
		Prompt:     abs,
		PromptText: string(body),
		Repo:       "",
		Commit:     "",
		Timeout:    10 * time.Minute,
		Check:      "./check.sh",
		EstCostUSD: est,
		Example:    true,
		Fixture:    true,
	}
	if got != want {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	if !strings.Contains(got.PromptText, "off-by-one") {
		t.Fatalf("prompt text %q", got.PromptText)
	}
	if !filepath.IsAbs(got.Prompt) {
		t.Fatalf("prompt %q", got.Prompt)
	}
}

func plantTask(t *testing.T, parent, name, doc string, skipDoc bool, files map[string]string, repo string) string {
	t.Helper()
	dir := filepath.Join(parent, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if !skipDoc {
		if err := os.WriteFile(filepath.Join(dir, "task.toml"), []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for rel, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	switch repo {
	case "", "no":
	case "dir":
		if err := os.MkdirAll(filepath.Join(dir, "repo"), 0o755); err != nil {
			t.Fatal(err)
		}
	case "file":
		if err := os.WriteFile(filepath.Join(dir, "repo"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("repo kind %q", repo)
	}
	return dir
}
