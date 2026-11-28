// Package bench loads a benchmark suite from disk and plans runs against a spend cap.
//
// A suite directory holds suite.toml, which lists the enabled tasks. Each task
// directory holds task.toml, a prompt file and a check script. LoadSuite returns
// those tasks in the order suite.toml names them.
package bench

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
)

const (
	suiteFile = "suite.toml"
	taskFile  = "task.toml"
	repoDir   = "repo"

	defaultPrompt = "prompt.md"
	defaultCheck  = "./check.sh"

	defaultTimeout = 10 * time.Minute
	maxTimeout     = 2 * time.Hour
)

// DefaultSpendCapUSD is the cap used when suite.toml omits spend_cap_usd or sets it to 0.
const DefaultSpendCapUSD = 5.0

// Suite is a benchmark suite directory and the tasks enabled in suite.toml.
type Suite struct {
	Dir         string
	SpendCapUSD float64
	Tasks       []Task
}

// Task is one benchmark task directory.
type Task struct {
	Name       string
	Kind       string
	Dir        string
	Prompt     string // absolute path of the prompt file
	PromptText string
	Repo       string
	Commit     string
	Timeout    time.Duration
	Check      string // path relative to Dir, as written in task.toml
	EstCostUSD float64
	Example    bool
	Fixture    bool // Repo is empty and Dir/repo is a directory
}

type suiteFileDoc struct {
	SpendCapUSD float64  `toml:"spend_cap_usd"`
	Tasks       []string `toml:"tasks"`
}

type taskFileDoc struct {
	Name       string  `toml:"name"`
	Kind       string  `toml:"kind"`
	Prompt     string  `toml:"prompt"`
	Repo       string  `toml:"repo"`
	Commit     string  `toml:"commit"`
	Timeout    string  `toml:"timeout"`
	Check      string  `toml:"check"`
	EstCostUSD float64 `toml:"est_cost_usd"`
	Example    bool    `toml:"example"`
}

// LoadSuite reads dir/suite.toml and loads each enabled task, in file order.
// An empty task list is valid. spend_cap_usd defaults to DefaultSpendCapUSD when
// it is missing or 0. A negative cap, an unknown key, or a duplicate task name is an error.
func LoadSuite(dir string) (*Suite, error) {
	var doc suiteFileDoc
	if err := decodeTOML(filepath.Join(dir, suiteFile), &doc); err != nil {
		return nil, fmt.Errorf("suite: %w", err)
	}
	if doc.SpendCapUSD < 0 {
		return nil, fmt.Errorf("suite: spend_cap_usd: must be >= 0")
	}
	capUSD := doc.SpendCapUSD
	if capUSD == 0 {
		capUSD = DefaultSpendCapUSD
	}

	tasks := make([]Task, 0, len(doc.Tasks))
	seen := make(map[string]struct{}, len(doc.Tasks))
	for _, name := range doc.Tasks {
		task, err := LoadTask(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		if _, ok := seen[task.Name]; ok {
			return nil, fmt.Errorf("suite: tasks: duplicate name %q", task.Name)
		}
		seen[task.Name] = struct{}{}
		tasks = append(tasks, task)
	}
	return &Suite{Dir: dir, SpendCapUSD: capUSD, Tasks: tasks}, nil
}

// LoadTask reads dir/task.toml and the prompt and check files it points at.
// Errors name the task (the directory base name) and the field that failed.
func LoadTask(dir string) (Task, error) {
	base := filepath.Base(dir)
	var doc taskFileDoc
	if err := decodeTOML(filepath.Join(dir, taskFile), &doc); err != nil {
		return Task{}, fmt.Errorf("task %s: %w", base, err)
	}
	if doc.Name == "" {
		return Task{}, taskMsg(base, "name", "required")
	}
	if doc.Name != base {
		return Task{}, taskMsg(base, "name", fmt.Sprintf("got %q, want %q", doc.Name, base))
	}
	if doc.Kind == "" {
		return Task{}, taskMsg(base, "kind", "required")
	}

	timeout, err := parseTimeout(base, doc.Timeout)
	if err != nil {
		return Task{}, err
	}
	if doc.EstCostUSD < 0 {
		return Task{}, taskMsg(base, "est_cost_usd", "must be >= 0")
	}
	check, err := resolveCheck(dir, base, doc.Check)
	if err != nil {
		return Task{}, err
	}
	prompt, text, err := readPrompt(dir, base, doc.Prompt)
	if err != nil {
		return Task{}, err
	}
	fixture, err := resolveRepo(dir, base, doc.Repo, doc.Commit)
	if err != nil {
		return Task{}, err
	}

	return Task{
		Name:       doc.Name,
		Kind:       doc.Kind,
		Dir:        dir,
		Prompt:     prompt,
		PromptText: text,
		Repo:       doc.Repo,
		Commit:     doc.Commit,
		Timeout:    timeout,
		Check:      check,
		EstCostUSD: doc.EstCostUSD,
		Example:    doc.Example,
		Fixture:    fixture,
	}, nil
}

func parseTimeout(task, raw string) (time.Duration, error) {
	if raw == "" {
		return defaultTimeout, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, taskErr(task, "timeout", err)
	}
	if d <= 0 || d > maxTimeout {
		return 0, taskMsg(task, "timeout", "must be > 0 and <= 2h")
	}
	return d, nil
}

// resolveCheck defaults check, rejects absolute paths and any path containing "..",
// and requires the file to exist inside dir.
func resolveCheck(dir, task, check string) (string, error) {
	if check == "" {
		check = defaultCheck
	}
	if filepath.IsAbs(check) || strings.Contains(check, "..") {
		return "", taskMsg(task, "check", fmt.Sprintf("path %q escapes the task directory", check))
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", taskErr(task, "check", err)
	}
	full := filepath.Join(absDir, check)
	rel, err := filepath.Rel(absDir, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", taskMsg(task, "check", fmt.Sprintf("path %q escapes the task directory", check))
	}
	if _, err := os.Stat(full); err != nil {
		return "", taskErr(task, "check", err)
	}
	return check, nil
}

func readPrompt(dir, task, prompt string) (string, string, error) {
	if prompt == "" {
		prompt = defaultPrompt
	}
	if !filepath.IsAbs(prompt) {
		prompt = filepath.Join(dir, prompt)
	}
	abs, err := filepath.Abs(prompt)
	if err != nil {
		return "", "", taskErr(task, "prompt", err)
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		return "", "", taskErr(task, "prompt", err)
	}
	if strings.TrimSpace(string(b)) == "" {
		return "", "", taskMsg(task, "prompt", "empty")
	}
	return abs, string(b), nil
}

// resolveRepo reports Fixture when repo is empty. A commit then needs a repo,
// and dir/repo must be a directory.
func resolveRepo(dir, task, repo, commit string) (bool, error) {
	if repo != "" {
		return false, nil
	}
	if commit != "" {
		return false, taskMsg(task, "commit", "set without repo")
	}
	path := filepath.Join(dir, repoDir)
	st, err := os.Stat(path)
	if err != nil {
		return false, taskErr(task, "repo", err)
	}
	if !st.IsDir() {
		return false, taskMsg(task, "repo", path+" is not a directory")
	}
	return true, nil
}

func decodeTOML(path string, dest any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dest); err != nil {
		return unknownKeys(err)
	}
	return nil
}

// unknownKeys rewrites a strict-mode failure so the message names every unknown key.
func unknownKeys(err error) error {
	var strict *toml.StrictMissingError
	if !errors.As(err, &strict) {
		return err
	}
	keys := make([]string, 0, len(strict.Errors))
	for _, e := range strict.Errors {
		k := strings.Join(e.Key(), ".")
		if k == "" {
			k = "unknown"
		}
		keys = append(keys, k)
	}
	return fmt.Errorf("unknown keys: %s: %w", strings.Join(keys, ", "), err)
}

func taskMsg(task, field, msg string) error {
	return fmt.Errorf("task %s: %s: %s", task, field, msg)
}

func taskErr(task, field string, err error) error {
	return fmt.Errorf("task %s: %s: %w", task, field, err)
}
