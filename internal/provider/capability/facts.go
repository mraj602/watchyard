// Package capability holds what is known about each provider model as facts: efforts,
// context sizes, prices, quota groups, each with where it came from. It never says how
// good a model is at anything: quality is always "unknown" here, and pass rates come only
// from recorded jobs (internal/jobs Measure). The owner can override a price or disable a
// model with [capability."<provider>/<model>"] in config.toml; such facts say from: "config".
package capability

import (
	_ "embed"
	"fmt"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/mraj602/watchyard/internal/config"
)

//go:embed defaults.toml
var defaultsTOML []byte

// Unknown is the value of a fact nobody can cite.
const Unknown = "unknown"

// From values: where a fact table came from.
const (
	FromDefaults = "defaults"
	FromConfig   = "config"
)

// AllowedKeys are the keys a defaults.toml table may have.
var AllowedKeys = []string{"efforts", "context_tokens", "price_input", "price_output", "price_cache_read",
	"price_note", "price_relative", "quota_group", "plan_limits", "quality", "source"}

// PriceKeys are the keys that hold a price (USD per million tokens) or a relative price;
// a known value needs a source.
var PriceKeys = []string{"price_input", "price_output", "price_cache_read", "price_relative"}

// Fact is one model's facts. A nil pointer or empty list means unknown.
type Fact struct {
	Provider       string   `json:"provider"`
	Model          string   `json:"model"`
	Efforts        []string `json:"efforts"`
	ContextTokens  []int64  `json:"context_tokens"`
	PriceInput     *float64 `json:"price_input"`
	PriceOutput    *float64 `json:"price_output"`
	PriceCacheRead *float64 `json:"price_cache_read"`
	PriceNote      string   `json:"price_note"`
	PriceRelative  string   `json:"price_relative"`
	QuotaGroup     string   `json:"quota_group"`
	PlanLimits     string   `json:"plan_limits"`
	// Quality is always "unknown": capability facts never rate a model.
	Quality  string `json:"quality"`
	Source   string `json:"source"`
	Disabled bool   `json:"disabled"`
	From     string `json:"from"`
}

// Key is "<provider>/<model>".
func (f Fact) Key() string { return f.Provider + "/" + f.Model }

// Raw parses the embedded defaults.toml as plain tables (for the lint test).
func Raw() (map[string]map[string]any, error) {
	var m map[string]map[string]any
	if err := toml.Unmarshal(defaultsTOML, &m); err != nil {
		return nil, fmt.Errorf("capability defaults: %w", err)
	}
	return m, nil
}

// Defaults returns the built-in facts, sorted by provider then model.
func Defaults() ([]Fact, error) {
	raw, err := Raw()
	if err != nil {
		return nil, err
	}
	out := make([]Fact, 0, len(raw))
	for key, t := range raw {
		f, err := fromTable(key, t)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	sortFacts(out)
	return out, nil
}

// Facts returns the built-in facts with the config overrides merged in. An override of a
// model the defaults do not list adds it, every other fact unknown.
func Facts(c config.Config) ([]Fact, error) {
	fs, err := Defaults()
	if err != nil {
		return nil, err
	}
	return Merge(fs, c.Capability), nil
}

// Merge applies overrides (keyed "<provider>/<model>") to facts. Only prices, the price
// note, the source and disabled can be overridden; a merged fact says from: "config".
// Quality stays "unknown": an override never sets a pass rate.
func Merge(facts []Fact, ov map[string]config.CapabilityOverride) []Fact {
	out := append([]Fact(nil), facts...)
	idx := map[string]int{}
	for i, f := range out {
		idx[f.Key()] = i
	}
	for _, key := range sortedKeys(ov) {
		o := ov[key]
		p, m, ok := strings.Cut(key, "/")
		if !ok || p == "" || m == "" {
			continue
		}
		i, found := idx[key]
		if !found {
			out = append(out, Fact{Provider: p, Model: m, Quality: Unknown, PriceRelative: Unknown,
				QuotaGroup: Unknown, PlanLimits: Unknown})
			i = len(out) - 1
			idx[key] = i
		}
		f := &out[i]
		if o.PriceInput != nil {
			f.PriceInput = ptr(*o.PriceInput)
		}
		if o.PriceOutput != nil {
			f.PriceOutput = ptr(*o.PriceOutput)
		}
		if o.PriceCacheRead != nil {
			f.PriceCacheRead = ptr(*o.PriceCacheRead)
		}
		if o.PriceNote != "" {
			f.PriceNote = o.PriceNote
		}
		if o.Disabled != nil {
			f.Disabled = *o.Disabled
		}
		if o.Source != "" {
			f.Source = o.Source
		} else if o.PriceInput != nil || o.PriceOutput != nil || o.PriceCacheRead != nil {
			f.Source = "config.toml"
		}
		f.Quality = Unknown
		f.From = FromConfig
	}
	sortFacts(out)
	return out
}

func fromTable(key string, t map[string]any) (Fact, error) {
	p, m, ok := strings.Cut(key, "/")
	if !ok || p == "" || m == "" {
		return Fact{}, fmt.Errorf("capability defaults: table %q is not <provider>/<model>", key)
	}
	f := Fact{Provider: p, Model: m, From: FromDefaults}
	var err error
	if f.Efforts, err = stringList(t["efforts"]); err != nil {
		return f, fmt.Errorf("%s.efforts: %w", key, err)
	}
	if f.ContextTokens, err = ints(t["context_tokens"]); err != nil {
		return f, fmt.Errorf("%s.context_tokens: %w", key, err)
	}
	for k, dst := range map[string]**float64{"price_input": &f.PriceInput, "price_output": &f.PriceOutput, "price_cache_read": &f.PriceCacheRead} {
		v, err := price(t[k])
		if err != nil {
			return f, fmt.Errorf("%s.%s: %w", key, k, err)
		}
		*dst = v
	}
	f.PriceNote = str(t["price_note"])
	f.PriceRelative = str(t["price_relative"])
	f.QuotaGroup = str(t["quota_group"])
	f.PlanLimits = str(t["plan_limits"])
	f.Quality = str(t["quality"])
	f.Source = str(t["source"])
	if f.PriceNote == Unknown {
		f.PriceNote = ""
	}
	return f, nil
}

// str is a string value, "unknown" for a missing one.
func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return Unknown
}

// IsUnknown reports whether a raw value is the "unknown" marker (or missing).
func IsUnknown(v any) bool {
	s, ok := v.(string)
	return v == nil || ok && s == Unknown
}

func stringList(v any) ([]string, error) {
	if IsUnknown(v) {
		return []string{}, nil
	}
	l, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("want a list of strings or %q", Unknown)
	}
	out := make([]string, 0, len(l))
	for _, x := range l {
		s, ok := x.(string)
		if !ok {
			return nil, fmt.Errorf("want a list of strings")
		}
		out = append(out, s)
	}
	return out, nil
}

func ints(v any) ([]int64, error) {
	if IsUnknown(v) {
		return []int64{}, nil
	}
	l, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("want a list of whole numbers or %q", Unknown)
	}
	out := make([]int64, 0, len(l))
	for _, x := range l {
		n, ok := x.(int64)
		if !ok || n <= 0 {
			return nil, fmt.Errorf("want positive whole numbers")
		}
		out = append(out, n)
	}
	return out, nil
}

func price(v any) (*float64, error) {
	if IsUnknown(v) {
		return nil, nil
	}
	switch n := v.(type) {
	case float64:
		if n >= 0 {
			return ptr(n), nil
		}
	case int64:
		if n >= 0 {
			return ptr(float64(n)), nil
		}
	}
	return nil, fmt.Errorf("want a price (USD per million tokens) or %q", Unknown)
}

func ptr(f float64) *float64 { return &f }

func sortFacts(fs []Fact) {
	sort.SliceStable(fs, func(i, j int) bool {
		if fs[i].Provider != fs[j].Provider {
			return fs[i].Provider < fs[j].Provider
		}
		return fs[i].Model < fs[j].Model
	})
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
