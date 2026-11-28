// Package agycli runs Google's Antigravity CLI (agy) for the facts Watchyard reports: the plan
// quota (`agy -p "/usage"`), the current model (`/model`), credits (`/credits`), the model
// list (`agy models`) and the remote-control instance (`agy remote-control status`). The slash
// commands answer locally and spend no model turn. Every call has a 30s timeout and its result
// is cached for 5 minutes (in memory, and on disk when Client.CacheDir is set).
//
// The account email comes from agy's own log (the applyAuthResult line); the credential file
// (oauth_creds.json) is never read. This package never starts agy's remote-control daemon; only
// `wy agy run` passes --remote-control to a run, when [providers.agy] remote_control is true.
package agycli

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mraj602/watchyard/internal/atomicfile"
)

const (
	// Timeout bounds one agy call.
	Timeout = 30 * time.Second
	// TTL is how long a result is reused.
	TTL = 5 * time.Minute
)

var (
	// ErrNotFound means no agy binary was found.
	ErrNotFound = errors.New("agy binary not found")
	// ErrAPIKey means agy runs on an API key: /usage exits 2 and there is no plan quota.
	ErrAPIKey = errors.New("api-key, no plan quota")
)

// Locate finds agy: LookPath("agy"), else ~/.local/bin/agy.
func Locate(home string) (string, error) {
	if p, err := exec.LookPath("agy"); err == nil {
		return p, nil
	}
	p := filepath.Join(home, ".local", "bin", "agy")
	if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
		return p, nil
	}
	return "", ErrNotFound
}

// Result is one finished agy call.
type Result struct {
	At   time.Time `json:"at"`
	Exit int       `json:"exit"`
	Out  string    `json:"out"`
}

// Client runs agy with caching. Bin is required.
type Client struct {
	Bin string
	Env []string // nil: this process's environment
	// Scope separates the cache entries of two logins that share a CacheDir (the account key).
	Scope    string
	CacheDir string // "" keeps the cache in memory only
	TTL      time.Duration
	Timeout  time.Duration
	Now      func() time.Time

	mu  sync.Mutex
	mem map[string]Result
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Client) ttl() time.Duration {
	if c.TTL != 0 {
		return c.TTL
	}
	return TTL
}

func cacheKey(bin string, args []string) string {
	h := sha256.Sum256([]byte(bin + "\x00" + strings.Join(args, "\x00")))
	return hex.EncodeToString(h[:8])
}

// Run runs agy with args, or returns a cached result younger than the TTL. A call that could
// not run (timeout, missing binary) is an error and is not cached; a non-zero exit is a Result.
func (c *Client) Run(ctx context.Context, args ...string) (Result, error) {
	key := cacheKey(c.Bin+"\x00"+c.Scope, args)
	now := c.now()
	c.mu.Lock()
	if c.mem == nil {
		c.mem = map[string]Result{}
	}
	if r, ok := c.mem[key]; ok && now.Sub(r.At) < c.ttl() && !r.At.After(now) {
		c.mu.Unlock()
		return r, nil
	}
	c.mu.Unlock()
	path := ""
	if c.CacheDir != "" {
		path = filepath.Join(c.CacheDir, "agy-"+key+".json")
		if b, err := os.ReadFile(path); err == nil {
			var r Result
			if json.Unmarshal(b, &r) == nil && now.Sub(r.At) < c.ttl() && !r.At.After(now) {
				c.mu.Lock()
				c.mem[key] = r
				c.mu.Unlock()
				return r, nil
			}
		}
	}
	to := c.Timeout
	if to == 0 {
		to = Timeout
	}
	cctx, cancel := context.WithTimeout(ctx, to)
	defer cancel()
	cmd := exec.CommandContext(cctx, c.Bin, args...)
	cmd.Env = c.Env
	cmd.Dir = os.TempDir()
	cmd.WaitDelay = 2 * time.Second // a child agy left behind must not hold the pipe open
	out, err := cmd.Output()
	r := Result{At: now, Out: string(out)}
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee) && cctx.Err() == nil:
		r.Exit = ee.ExitCode()
	case cctx.Err() != nil:
		return Result{}, fmt.Errorf("agy %s: timed out", strings.Join(args, " "))
	default:
		return Result{}, fmt.Errorf("agy %s: %v", strings.Join(args, " "), err)
	}
	c.mu.Lock()
	c.mem[key] = r
	c.mu.Unlock()
	if path != "" {
		if b, err := json.Marshal(r); err == nil && os.MkdirAll(c.CacheDir, 0o700) == nil {
			_ = atomicfile.Write(path, b, 0o600)
		}
	}
	return r, nil
}

func (c *Client) slash(ctx context.Context, cmd string) (json.RawMessage, error) {
	r, err := c.Run(ctx, "-p", cmd, "--output-format", "json")
	if err != nil {
		return nil, err
	}
	if r.Exit == 2 && cmd == "/usage" {
		return nil, ErrAPIKey
	}
	if r.Exit != 0 {
		return nil, fmt.Errorf("agy %s exited %d", cmd, r.Exit)
	}
	return CommandData([]byte(r.Out))
}

// CommandData returns command.data of a slash command's JSON answer.
func CommandData(b []byte) (json.RawMessage, error) {
	var v struct {
		Command struct {
			Data json.RawMessage `json:"data"`
		} `json:"command"`
	}
	if err := json.Unmarshal(b, &v); err != nil || len(v.Command.Data) == 0 || string(v.Command.Data) == "null" {
		return nil, errors.New("agy printed no command data")
	}
	return v.Command.Data, nil
}

// Bucket is one quota window of /usage.
type Bucket struct {
	ID                string    `json:"id"` // gemini-5h, gemini-weekly, 3p-5h, 3p-weekly
	Name              string    `json:"name"`
	Window            string    `json:"window"` // "5h" or "weekly"
	RemainingFraction float64   `json:"remaining_fraction"`
	ResetTime         time.Time `json:"reset_time"`
}

// Group is one quota group of /usage ("Gemini Models", "Claude and GPT models").
type Group struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Buckets     []Bucket `json:"buckets"`
}

// Usage is the data of /usage.
type Usage struct {
	Groups []Group `json:"groups"`
}

// ParseUsage reads command.data of /usage.
func ParseUsage(data []byte) (Usage, error) {
	var u Usage
	if err := json.Unmarshal(data, &u); err != nil {
		return Usage{}, fmt.Errorf("agy /usage: %w", err)
	}
	return u, nil
}

// Usage runs /usage; ErrAPIKey when agy is on an API key.
func (c *Client) Usage(ctx context.Context) (Usage, error) {
	d, err := c.slash(ctx, "/usage")
	if err != nil {
		return Usage{}, err
	}
	return ParseUsage(d)
}

// CurrentModel is the data of /model.
type CurrentModel struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Effort    string `json:"effort"`
	IsDefault bool   `json:"is_default"`
}

// ParseModel reads command.data of /model.
func ParseModel(data []byte) (CurrentModel, error) {
	var m CurrentModel
	if err := json.Unmarshal(data, &m); err != nil {
		return CurrentModel{}, fmt.Errorf("agy /model: %w", err)
	}
	return m, nil
}

// Model runs /model.
func (c *Client) Model(ctx context.Context) (CurrentModel, error) {
	d, err := c.slash(ctx, "/model")
	if err != nil {
		return CurrentModel{}, err
	}
	return ParseModel(d)
}

// Credits is the data of /credits.
type Credits struct {
	Remaining  float64 `json:"remaining_credits"`
	UpgradeURI string  `json:"upgrade_uri"`
}

// ParseCredits reads command.data of /credits.
func ParseCredits(data []byte) (Credits, error) {
	var v Credits
	if err := json.Unmarshal(data, &v); err != nil {
		return Credits{}, fmt.Errorf("agy /credits: %w", err)
	}
	return v, nil
}

// Credits runs /credits.
func (c *Client) Credits(ctx context.Context) (Credits, error) {
	d, err := c.slash(ctx, "/credits")
	if err != nil {
		return Credits{}, err
	}
	return ParseCredits(d)
}

// ModelLine is one line of `agy models`.
type ModelLine struct {
	ID   string
	Name string
}

// ParseModels reads `agy models`: "<id>\t<Name>" lines after "Fetching available models...".
func ParseModels(s string) []ModelLine {
	var out []ModelLine
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimRight(l, "\r")
		id, name, ok := strings.Cut(l, "\t")
		id = strings.TrimSpace(id)
		if !ok || id == "" || strings.ContainsAny(id, " ") {
			continue
		}
		out = append(out, ModelLine{ID: id, Name: strings.TrimSpace(name)})
	}
	return out
}

// Models runs `agy models`.
func (c *Client) Models(ctx context.Context) ([]ModelLine, error) {
	r, err := c.Run(ctx, "models")
	if err != nil {
		return nil, err
	}
	if r.Exit != 0 {
		return nil, fmt.Errorf("agy models exited %d", r.Exit)
	}
	return ParseModels(r.Out), nil
}

var (
	rcURLRe  = regexp.MustCompile(`https://antigravity\.google\.com/r/([A-Za-z0-9_.-]+)`)
	rcLineRe = regexp.MustCompile(`(?i)\binstance(?:[ _-]?(?:name|id))?\s*[:=]\s*([A-Za-z0-9_.-]+)`)
)

// ParseRemoteControl reads the instance name from `agy remote-control status`: an /r/<id>
// link or an "instance: <id>" line; "" while agy says it is not assigned yet.
func ParseRemoteControl(s string) string {
	if strings.Contains(strings.ToLower(s), "not assigned") {
		return ""
	}
	if m := rcURLRe.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	if m := rcLineRe.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

// RemoteControlInstance runs `agy remote-control status` (it only reports; it starts nothing).
func (c *Client) RemoteControlInstance(ctx context.Context) (string, error) {
	r, err := c.Run(ctx, "remote-control", "status")
	if err != nil {
		return "", err
	}
	return ParseRemoteControl(r.Out), nil
}

// Version runs `agy --version` (first line, "" when it prints nothing).
func (c *Client) Version(ctx context.Context) string {
	r, err := c.Run(ctx, "--version")
	if err != nil || r.Exit != 0 {
		return ""
	}
	v, _, _ := strings.Cut(strings.TrimSpace(r.Out), "\n")
	return v
}

// RunResult is the JSON of a headless `agy -p <prompt> --output-format json` run.
type RunResult struct {
	ConversationID  string  `json:"conversation_id"`
	Status          string  `json:"status"`
	DurationSeconds float64 `json:"duration_seconds"`
	NumTurns        int     `json:"num_turns"`
	Usage           struct {
		InputTokens     int64 `json:"input_tokens"`
		OutputTokens    int64 `json:"output_tokens"`
		ThinkingTokens  int64 `json:"thinking_tokens"`
		CacheReadTokens int64 `json:"cache_read_tokens"`
		TotalTokens     int64 `json:"total_tokens"`
	} `json:"usage"`
}

// ParseRun reads a run's JSON; the response text is not kept.
func ParseRun(b []byte) (RunResult, error) {
	var r RunResult
	if err := json.Unmarshal(b, &r); err != nil {
		return RunResult{}, fmt.Errorf("agy run: %w", err)
	}
	return r, nil
}

var emailRe = regexp.MustCompile(`applyAuthResult: email=([^,\s]+)`)

// EmailFromLog returns the last applyAuthResult email in a log text ("" when none).
func EmailFromLog(s string) string {
	ms := emailRe.FindAllStringSubmatch(s, -1)
	if len(ms) == 0 {
		return ""
	}
	return ms[len(ms)-1][1]
}

// LogDir is agy's log folder under home.
func LogDir(home string) string {
	return filepath.Join(home, ".gemini", "antigravity-cli", "log")
}

// Email reads the signed-in email from agy's logs: the newest cli-*.log (by name, then
// modification time), then cli.log. "" when no log names one.
func Email(home string) string {
	dir := LogDir(home)
	logs, _ := filepath.Glob(filepath.Join(dir, "cli-*.log"))
	type lf struct {
		path string
		mod  time.Time
	}
	var fs []lf
	for _, p := range logs {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			fs = append(fs, lf{p, fi.ModTime()})
		}
	}
	sort.Slice(fs, func(i, j int) bool {
		if !fs[i].mod.Equal(fs[j].mod) {
			return fs[i].mod.After(fs[j].mod)
		}
		return fs[i].path > fs[j].path
	})
	cands := make([]string, 0, len(fs)+1)
	for _, f := range fs {
		cands = append(cands, f.path)
	}
	cands = append(cands, filepath.Join(dir, "cli.log"))
	for _, p := range cands {
		if e := scanEmail(p); e != "" {
			return e
		}
	}
	return ""
}

func scanEmail(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	last := ""
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		if l := sc.Text(); strings.Contains(l, "applyAuthResult") {
			if e := EmailFromLog(l); e != "" {
				last = e
			}
		}
	}
	return last
}

// UsedPct converts a remaining fraction to a used percentage, 0-100.
func UsedPct(remaining float64) float64 {
	v := (1 - remaining) * 100
	if v < 0 {
		v = 0
	}
	if v > 100 {
		v = 100
	}
	v, _ = strconv.ParseFloat(strconv.FormatFloat(v, 'f', 4, 64), 64)
	return v
}
