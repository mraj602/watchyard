// Package codexcli runs OpenAI's Codex CLI (codex) for the facts Watchyard reports: the
// version (`codex --version`), whether it is signed in (`codex login status`), and the
// account, plan limits and model list `codex app-server` answers over stdio JSON-RPC
// (account/read, account/rateLimits/read, model/list). None of these runs a model turn.
// It also reads the JSON lines of a headless `codex exec --json` run (exec.go).
//
// Written from the public source at tag rust-v0.180.0; see docs/providers.md, Codex, for
// what has not been run against the real CLI. auth.json is never opened, the text of
// `login status` (it can show part of an API key) is never kept, and account/read is
// asked with refreshToken false.
package codexcli

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mraj602/watchyard/internal/atomicfile"
)

const (
	// Timeout bounds one codex call (the whole app-server exchange).
	Timeout = 20 * time.Second
	// TTL is how long a result is reused.
	TTL = 5 * time.Minute
)

// ErrNotFound means no codex binary was found.
var ErrNotFound = errors.New("codex binary not found")

// Locate finds codex: LookPath("codex"), else ~/.local/bin/codex.
func Locate(home string) (string, error) {
	if p, err := exec.LookPath("codex"); err == nil {
		return p, nil
	}
	p := filepath.Join(home, ".local", "bin", "codex")
	if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
		return p, nil
	}
	return "", ErrNotFound
}

// Window is one rate limit window of account/rateLimits/read.
type Window struct {
	UsedPercent        float64 `json:"usedPercent"`
	WindowDurationMins *int64  `json:"windowDurationMins"`
	ResetsAt           *int64  `json:"resetsAt"` // Unix seconds
}

// Limits is the account's main rate limit snapshot.
type Limits struct {
	Primary   *Window `json:"primary"`
	Secondary *Window `json:"secondary"`
}

// Model is one entry of model/list.
type Model struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Efforts []string `json:"efforts,omitempty"`
	Default bool     `json:"default,omitempty"`
	Hidden  bool     `json:"hidden,omitempty"`
}

// Login methods.
const (
	MethodChatGPT = "chatgpt"
	MethodAPIKey  = "api-key"
)

// Info is what codex says about one login.
type Info struct {
	At       time.Time `json:"at"`
	SignedIn bool      `json:"signed_in"`
	Method   string    `json:"method,omitempty"` // MethodChatGPT, MethodAPIKey or ""
	Email    string    `json:"email,omitempty"`
	UserID   string    `json:"user_id,omitempty"`
	Plan     string    `json:"plan,omitempty"`
	Limits   *Limits   `json:"limits,omitempty"`
	// LimitsNote says why there are no limits.
	LimitsNote string  `json:"limits_note,omitempty"`
	Models     []Model `json:"models,omitempty"`
	ModelsNote string  `json:"models_note,omitempty"`
}

// Client runs codex with caching. Bin is required.
type Client struct {
	Bin string
	Env []string // nil: this process's environment
	// Scope separates the cache entries of two logins that share a CacheDir (the account key).
	Scope    string
	CacheDir string        // "" keeps the cache in memory only
	TTL      time.Duration // 0 is TTL; negative asks codex every time
	Timeout  time.Duration
	Now      func() time.Time
	// Version of the caller, sent as clientInfo.version.
	ClientVersion string

	mu  sync.Mutex
	mem *Info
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

func (c *Client) timeout() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	return Timeout
}

func (c *Client) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.Bin, args...)
	cmd.Env = c.Env
	cmd.Dir = os.TempDir()
	cmd.WaitDelay = 2 * time.Second // a child codex left behind must not hold the pipe open
	return cmd
}

// Version runs `codex --version` (first line, "" when it prints nothing).
func (c *Client) Version(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	out, err := c.command(ctx, "--version").Output()
	if err != nil {
		return ""
	}
	v, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return v
}

// loginStatus runs `codex login status`: exit 0 is signed in, exit 1 is not (or codex could
// not tell). Only the login method is taken from the text; the text itself is dropped.
func (c *Client) loginStatus(ctx context.Context) (bool, string, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	out, err := c.command(ctx, "login", "status").CombinedOutput()
	var ee *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return false, "", errors.New("codex login status: timed out")
	case errors.As(err, &ee):
		return false, "", nil
	case err != nil:
		return false, "", fmt.Errorf("codex login status: %w", err)
	}
	switch s := string(out); {
	case strings.Contains(s, "Logged in using ChatGPT"):
		return true, MethodChatGPT, nil
	case strings.Contains(s, "API key"):
		return true, MethodAPIKey, nil
	}
	return true, "", nil
}

func (c *Client) cachePath() string {
	h := sha256.Sum256([]byte(c.Bin + "\x00" + c.Scope))
	return filepath.Join(c.CacheDir, "codex-"+hex.EncodeToString(h[:8])+".json")
}

func (c *Client) fresh(i Info) bool {
	now := c.now()
	return now.Sub(i.At) < c.ttl() && !i.At.After(now)
}

// Info returns what codex says about this login, or a result younger than the TTL. A login
// that could not be asked is an error and is not cached; limits or models codex would not
// give are notes on an otherwise good result.
func (c *Client) Info(ctx context.Context) (Info, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.mem != nil && c.fresh(*c.mem) {
		return *c.mem, nil
	}
	if c.CacheDir != "" && c.ttl() > 0 {
		if b, err := os.ReadFile(c.cachePath()); err == nil {
			var i Info
			if json.Unmarshal(b, &i) == nil && c.fresh(i) {
				c.mem = &i
				return i, nil
			}
		}
	}
	i := Info{At: c.now()}
	var err error
	if i.SignedIn, i.Method, err = c.loginStatus(ctx); err != nil {
		return Info{}, err
	}
	if i.SignedIn {
		c.appServer(ctx, &i)
	}
	// A caller that gave up leaves a partial answer: do not serve it to the next one.
	if ctx.Err() != nil {
		return i, nil
	}
	c.mem = &i
	if c.CacheDir != "" && c.ttl() > 0 {
		if b, err := json.Marshal(i); err == nil && os.MkdirAll(c.CacheDir, 0o700) == nil {
			_ = atomicfile.Write(c.cachePath(), b, 0o600)
		}
	}
	return i, nil
}

type rpcReply struct {
	ID     *int            `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// maxReply bounds what is read from one app-server exchange.
const maxReply = 8 << 20

// Request ids of the exchange.
const (
	idInit = iota + 1
	idAccount
	idLimits
	idModels
)

// appServer fills i from one `codex app-server` exchange. stdin stays open until every
// answer is in: the server drops pending requests when it closes.
func (c *Client) appServer(ctx context.Context, i *Info) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	got, err := c.exchange(ctx)
	why := "codex app-server gave no answer"
	if err != nil {
		why = err.Error()
	}
	note := func(id int, method string) (json.RawMessage, string) {
		r, ok := got[id]
		switch {
		case !ok:
			return nil, method + ": " + why
		case r.Error != nil:
			return nil, method + ": " + oneLine(r.Error.Message)
		}
		return r.Result, ""
	}

	if res, _ := note(idAccount, "account/read"); res != nil {
		var v struct {
			Account *struct {
				Email    *string `json:"email"`
				PlanType string  `json:"planType"`
			} `json:"account"`
			UserID *string `json:"userId"`
		}
		if json.Unmarshal(res, &v) == nil {
			if v.Account != nil {
				i.Plan = v.Account.PlanType
				if v.Account.Email != nil {
					i.Email = *v.Account.Email
				}
			}
			if v.UserID != nil {
				i.UserID = *v.UserID
			}
		}
	}

	res, n := note(idLimits, "account/rateLimits/read")
	if res != nil {
		var v struct {
			RateLimits *Limits `json:"rateLimits"`
		}
		switch err := json.Unmarshal(res, &v); {
		case err != nil || v.RateLimits == nil || v.RateLimits.Primary == nil && v.RateLimits.Secondary == nil:
			n = "codex reported no rate limit window"
		default:
			i.Limits = v.RateLimits
		}
	}
	i.LimitsNote = n

	res, n = note(idModels, "model/list")
	if res != nil {
		var v struct {
			Data []struct {
				ID          string `json:"id"`
				Model       string `json:"model"`
				DisplayName string `json:"displayName"`
				Hidden      bool   `json:"hidden"`
				IsDefault   bool   `json:"isDefault"`
				Efforts     []struct {
					ReasoningEffort string `json:"reasoningEffort"`
				} `json:"supportedReasoningEfforts"`
			} `json:"data"`
		}
		if err := json.Unmarshal(res, &v); err != nil {
			n = "model/list: " + err.Error()
		}
		for _, m := range v.Data {
			id := m.Model // what --model takes; id is the picker's own key
			if id == "" {
				id = m.ID
			}
			if id == "" {
				continue
			}
			x := Model{ID: id, Name: m.DisplayName, Default: m.IsDefault, Hidden: m.Hidden}
			for _, e := range m.Efforts {
				x.Efforts = append(x.Efforts, e.ReasoningEffort)
			}
			i.Models = append(i.Models, x)
		}
	}
	i.ModelsNote = n
}

// exitGrace is how long app-server has to exit by itself once its stdin is closed.
const exitGrace = 2 * time.Second

// noRemoteControlEnv keeps the app-server of a probe from bringing up codex's remote control,
// which it otherwise does when the user has turned it on (codex's own daemon marker,
// app-server-transport; an older codex ignores it).
const noRemoteControlEnv = "CODEX_INTERNAL_APP_SERVER_REMOTE_CONTROL_DISABLED=1"

// exchange starts app-server, does the initialize handshake, sends the three reads and
// returns the answers by id (those that arrived, when it also returns an error).
func (c *Client) exchange(ctx context.Context) (map[int]rpcReply, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := c.command(ctx, "app-server")
	cmd.Env = append(cmd.Environ(), noRemoteControlEnv)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("codex app-server: %w", err)
	}
	// A killed server's children can keep the pipe open; closing our end unblocks the read.
	stop := context.AfterFunc(ctx, func() { _ = out.Close() })
	defer func() {
		// The server exits when stdin closes. It writes its own state and refreshed logins
		// under CODEX_HOME, so it is killed only if it does not.
		_ = in.Close()
		kill := time.AfterFunc(exitGrace, cancel)
		_, _ = io.Copy(io.Discard, out)
		_ = cmd.Wait()
		kill.Stop()
		stop()
	}()

	got := map[int]rpcReply{}
	rd := bufio.NewReader(io.LimitReader(out, maxReply))
	await := func(ids ...int) error {
		for {
			missing := false
			for _, id := range ids {
				if _, ok := got[id]; !ok {
					missing = true
				}
			}
			if !missing {
				return nil
			}
			line, err := rd.ReadBytes('\n')
			var r rpcReply
			// A line with a method is a notification or a request of the server's own.
			if json.Unmarshal(line, &r) == nil && r.ID != nil && r.Method == "" {
				got[*r.ID] = r
			}
			if err != nil {
				if ctx.Err() != nil {
					return errors.New("codex app-server: timed out")
				}
				return errors.New("codex app-server ended without answering")
			}
		}
	}
	send := func(msgs ...map[string]any) error {
		for _, m := range msgs {
			b, err := json.Marshal(m)
			if err != nil {
				return err
			}
			if _, err := in.Write(append(b, '\n')); err != nil {
				return fmt.Errorf("codex app-server: %w", err)
			}
		}
		return nil
	}
	version := c.ClientVersion
	if version == "" {
		version = "0"
	}
	if err := send(map[string]any{"method": "initialize", "id": idInit, "params": map[string]any{
		"clientInfo": map[string]string{"name": "watchyard", "title": "Watchyard", "version": version}}}); err != nil {
		return got, err
	}
	if err := await(idInit); err != nil {
		return got, err
	}
	if e := got[idInit].Error; e != nil {
		return got, errors.New("codex app-server initialize: " + oneLine(e.Message))
	}
	if err := send(
		map[string]any{"method": "initialized", "params": map[string]any{}},
		map[string]any{"method": "account/read", "id": idAccount, "params": map[string]any{"refreshToken": false}},
		map[string]any{"method": "account/rateLimits/read", "id": idLimits},
		map[string]any{"method": "model/list", "id": idModels, "params": map[string]any{"limit": 100, "includeHidden": false}},
	); err != nil {
		return got, err
	}
	return got, await(idAccount, idLimits, idModels)
}

// oneLine keeps an error message short enough for a note. The note reaches the hub and the
// board, so the HTTP response codex quotes in a backend error is cut off.
func oneLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	for _, m := range []string{"; content-type=", "; body=", " body="} {
		s, _, _ = strings.Cut(s, m)
	}
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200])
	}
	return s
}
