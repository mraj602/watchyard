package grok

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/atomicfile"
	"github.com/mraj602/watchyard/internal/provider"
)

// The grok.com rate limits the desktop app reads inside a Grok tab reach wy through `wy
// providers web-reading` and are kept in <state>/providers/web-grok-<account>.json. They are
// grok.com's own limits, not Grok Build's plan quota (docs/providers.md).
const (
	// WebMaxInput bounds the stdin of `wy providers web-reading`.
	WebMaxInput = 16 << 10
	// WebMaxWindows bounds the windows of one reading.
	WebMaxWindows = 16
	// WebFresh is how long a reading counts.
	WebFresh = 30 * time.Minute
)

var (
	webKeyRe     = regexp.MustCompile(`^grok\.web\.[a-z0-9._-]{1,60}$`)
	webAccountRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,40}$`)
)

// WebWindow is one stored grok.com window.
type WebWindow struct {
	Key       string     `json:"key"`
	Label     string     `json:"label,omitempty"`
	Span      string     `json:"span,omitempty"`
	UsedPct   *float64   `json:"used_pct"`
	ResetsAt  *time.Time `json:"resets_at"`
	Remaining *int64     `json:"remaining"`
	Total     *int64     `json:"total"`
}

// WebReading is the stored grok.com reading of one account.
type WebReading struct {
	At      time.Time   `json:"at"`
	Windows []WebWindow `json:"windows"`
	Note    string      `json:"note,omitempty"`
}

// ValidWebAccount reports whether key has the shape of an account key.
func ValidWebAccount(key string) bool { return webAccountRe.MatchString(key) }

// WebPath is where the reading of account key lives under dir (<state>/providers).
func WebPath(dir, key string) string { return filepath.Join(dir, "web-grok-"+key+".json") }

func plainText(s string, max int) bool {
	return len(s) <= max && !strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

// ParseWebReading reads and validates the stdin of `wy providers web-reading`: at most
// WebMaxInput bytes, the fields below and nothing else is kept. used_pct is clamped to 0..100.
func ParseWebReading(r io.Reader) (WebReading, error) {
	b, err := io.ReadAll(io.LimitReader(r, WebMaxInput+1))
	if err != nil {
		return WebReading{}, err
	}
	if len(b) > WebMaxInput {
		return WebReading{}, fmt.Errorf("input is over %d bytes", WebMaxInput)
	}
	var in struct {
		At      *time.Time `json:"at"`
		Windows []struct {
			Key       string     `json:"key"`
			Label     string     `json:"label"`
			Span      string     `json:"span"`
			UsedPct   *float64   `json:"used_pct"`
			ResetsAt  *time.Time `json:"resets_at"`
			Remaining *int64     `json:"remaining"`
			Total     *int64     `json:"total"`
		} `json:"windows"`
		Note string `json:"note"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	if err := dec.Decode(&in); err != nil {
		return WebReading{}, fmt.Errorf("input is not the expected JSON: %w", err)
	}
	if in.At == nil || in.At.IsZero() {
		return WebReading{}, errors.New("at is missing (RFC 3339)")
	}
	if len(in.Windows) > WebMaxWindows {
		return WebReading{}, fmt.Errorf("%d windows, limit is %d", len(in.Windows), WebMaxWindows)
	}
	if !plainText(in.Note, 200) {
		return WebReading{}, errors.New("bad note")
	}
	out := WebReading{At: in.At.UTC(), Windows: []WebWindow{}, Note: in.Note}
	for i, w := range in.Windows {
		if !webKeyRe.MatchString(w.Key) {
			return WebReading{}, fmt.Errorf("window %d: bad key", i)
		}
		if !plainText(w.Label, 80) || !plainText(w.Span, 16) {
			return WebReading{}, fmt.Errorf("window %d: bad label or span", i)
		}
		ww := WebWindow{Key: w.Key, Label: w.Label, Span: w.Span, Remaining: w.Remaining, Total: w.Total}
		if w.UsedPct != nil {
			if math.IsNaN(*w.UsedPct) || math.IsInf(*w.UsedPct, 0) {
				return WebReading{}, fmt.Errorf("window %d: used_pct is not finite", i)
			}
			v := math.Max(0, math.Min(100, *w.UsedPct))
			ww.UsedPct = &v
		}
		if w.ResetsAt != nil {
			t := w.ResetsAt.UTC()
			ww.ResetsAt = &t
		}
		if (w.Remaining != nil && *w.Remaining < 0) || (w.Total != nil && *w.Total < 0) {
			return WebReading{}, fmt.Errorf("window %d: negative remaining or total", i)
		}
		out.Windows = append(out.Windows, ww)
	}
	return out, nil
}

// WriteWebReading stores rd atomically, mode 0600, under dir (created when missing).
func WriteWebReading(dir, key string, rd WebReading) error {
	if !ValidWebAccount(key) {
		return fmt.Errorf("bad account key %q", key)
	}
	b, err := json.Marshal(rd)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return atomicfile.Write(WebPath(dir, key), append(b, '\n'), 0o600)
}

// ReadWebReading loads the stored reading; a missing, unreadable or corrupt file is false.
func ReadWebReading(dir, key string) (WebReading, bool) {
	if dir == "" || !ValidWebAccount(key) {
		return WebReading{}, false
	}
	b, err := os.ReadFile(WebPath(dir, key))
	if err != nil || len(b) > 4*WebMaxInput {
		return WebReading{}, false
	}
	var rd WebReading
	if json.Unmarshal(b, &rd) != nil || rd.At.IsZero() || len(rd.Windows) > WebMaxWindows {
		return WebReading{}, false
	}
	return rd, true
}

// webWindows turns the stored windows into reading windows (never estimates).
func webWindows(rd WebReading) []provider.Window {
	out := make([]provider.Window, 0, len(rd.Windows))
	for _, w := range rd.Windows {
		out = append(out, provider.Window{Key: w.Key, Label: w.Label, Span: w.Span, UsedPct: w.UsedPct,
			ResetsAt: w.ResetsAt, Remaining: w.Remaining, Total: w.Total})
	}
	return out
}

// mergeWeb adds the grok.com reading of account key to r: fresh windows go before the
// estimates (Known and, unless grok printed its plan usage, Source web once one has a
// percentage); a stale reading only adds a note when there is none.
func (p *Provider) mergeWeb(r *provider.Reading, key string) {
	rd, ok := ReadWebReading(p.WebDir, key)
	if !ok {
		return
	}
	age := r.At.Sub(rd.At)
	if age > WebFresh {
		if r.Note == "" {
			r.Note = "grok.com limits last read " + provider.FormatSpan(age) + " ago"
		}
		return
	}
	ws := webWindows(rd)
	r.Windows = append(ws, r.Windows...)
	for _, w := range ws {
		if w.UsedPct != nil {
			r.Known = true
			if r.Source != provider.SourceCLIUsage {
				r.Source = provider.SourceWeb
			}
			break
		}
	}
}
