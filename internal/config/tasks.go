package config

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Tasks is the [tasks] table: the job kinds `wy job` accepts and how `wy job measure`
// aggregates them (docs/providers.md, Jobs). Kinds are config, not code: the defaults
// below are only what a machine without a [tasks] table gets.
type Tasks struct {
	Kinds []string `toml:"kinds"`
	// MinSamples is the fewest judged jobs a pass rate is shown for (fewer: null).
	MinSamples int64 `toml:"min_samples"`
	// Window is how far back `wy job measure` looks: "30d", or a Go duration ("720h").
	Window string `toml:"window"`
	// Defaults are optional pins, kind -> "<provider>/<model>" (tasks.defaults.<kind>).
	Defaults map[string]string `toml:"defaults"`
}

// CapabilityOverride is one [capability."<provider>/<model>"] table: a price or a
// disabled flag the owner sets over the built-in capability facts. Prices are USD per
// million tokens. It has no quality or pass-rate field: those are only ever measured.
type CapabilityOverride struct {
	PriceInput     *float64 `toml:"price_input"`
	PriceOutput    *float64 `toml:"price_output"`
	PriceCacheRead *float64 `toml:"price_cache_read"`
	PriceNote      string   `toml:"price_note"`
	Disabled       *bool    `toml:"disabled"`
	Source         string   `toml:"source"`
}

// DefaultTaskKinds are the [tasks] kinds of a config without them.
var DefaultTaskKinds = []string{"camera", "db", "search", "admin", "bounded-fix", "refactor", "review"}

const (
	tasksDefaultsPrefix = "tasks.defaults."
	capabilityPrefix    = "capability."
	defaultTaskWindow   = "30d"
	defaultMinSamples   = int64(5)
)

var (
	taskKindRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	// capModelRe is "<provider>/<model>"; model ids may hold dots (grok-4.7).
	capModelRe = regexp.MustCompile(`^(claude|grok|agy|codex)/[A-Za-z0-9][A-Za-z0-9._:-]{0,99}$`)
)

func init() {
	def := make([]any, 0, len(DefaultTaskKinds))
	for _, k := range DefaultTaskKinds {
		def = append(def, k)
	}
	known["tasks.kinds"] = spec{kind: kStrings, def: def}
	known["tasks.min_samples"] = spec{kind: kInt, def: defaultMinSamples}
	known["tasks.window"] = spec{kind: kString, def: defaultTaskWindow}
}

// capabilityFields are the fields of a [capability."p/m"] table.
var capabilityFields = []string{"price_input", "price_output", "price_cache_read", "price_note", "disabled", "source"}

// ParseTaskWindow reads tasks.window: "<n>d" or a Go duration, positive.
func ParseTaskWindow(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if n, ok := strings.CutSuffix(s, "d"); ok {
		d, err := strconv.Atoi(n)
		if err == nil && d > 0 {
			return time.Duration(d) * 24 * time.Hour, nil
		}
	} else if d, err := time.ParseDuration(s); err == nil && d > 0 {
		return d, nil
	}
	return 0, fmt.Errorf("tasks.window: want a number of days (30d) or a duration (720h), got %q", s)
}

// TaskWindow is tasks.window as a duration (30 days when unset or unreadable).
func (c Config) TaskWindow() time.Duration {
	if d, err := ParseTaskWindow(c.Tasks.Window); err == nil {
		return d
	}
	d, _ := ParseTaskWindow(defaultTaskWindow)
	return d
}

// ValidTaskKind reports whether kind is one of the configured tasks.kinds.
func (c Config) ValidTaskKind(kind string) bool {
	for _, k := range c.Tasks.Kinds {
		if k == kind {
			return true
		}
	}
	return false
}

func checkTaskKinds(v any) error {
	list, _ := v.([]any)
	if len(list) == 0 {
		return fmt.Errorf("tasks.kinds: give at least one kind")
	}
	for _, x := range list {
		k, _ := x.(string)
		if !taskKindRe.MatchString(k) {
			return fmt.Errorf("tasks.kinds: %q is not a kind (use a-z, 0-9 and -, at most 40 characters)", k)
		}
	}
	return nil
}

// capabilityKey splits "capability.<provider>/<model>.<field>" (the model may hold dots;
// the field never does).
func capabilityKey(key string) (model, field string, ok bool) {
	rest, ok := strings.CutPrefix(key, capabilityPrefix)
	if !ok {
		return "", "", false
	}
	i := strings.LastIndexByte(rest, '.')
	if i <= 0 {
		return "", "", false
	}
	model, field = rest[:i], rest[i+1:]
	if !capModelRe.MatchString(model) || !isCapabilityField(field) {
		return "", "", false
	}
	return model, field, true
}

func isCapabilityField(f string) bool {
	for _, x := range capabilityFields {
		if x == f {
			return true
		}
	}
	return false
}

func capabilityKeyUsage() error {
	return fmt.Errorf("usage: capability.<claude|grok|agy|codex>/<model>.<field> <value> (fields: %s)", strings.Join(capabilityFields, ", "))
}

func parseCapabilityField(key, field, v string) (any, error) {
	switch field {
	case "disabled":
		return parse(key, kBool, []string{v})
	case "price_input", "price_output", "price_cache_read":
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 {
			return nil, fmt.Errorf("%s: want a price in USD per million tokens (0 or more), got %q", key, v)
		}
		return f, nil
	}
	if len(v) > 300 {
		return nil, fmt.Errorf("%s: at most 300 characters", key)
	}
	return v, nil
}

// taskDefaultKey splits "tasks.defaults.<kind>".
func taskDefaultKey(key string) (kind string, ok bool) {
	kind, ok = strings.CutPrefix(key, tasksDefaultsPrefix)
	return kind, ok && taskKindRe.MatchString(kind)
}

func parseTaskDefault(key, v string) (any, error) {
	if !capModelRe.MatchString(v) {
		return nil, fmt.Errorf("%s: want <claude|grok|agy|codex>/<model>, got %q", key, v)
	}
	return v, nil
}

func unknownCapabilityKeys(v any) []string {
	m, ok := v.(map[string]any)
	if !ok {
		return []string{"capability"}
	}
	var out []string
	for _, model := range sortedKeys(m) {
		t, ok := m[model].(map[string]any)
		if !capModelRe.MatchString(model) || !ok {
			out = append(out, capabilityPrefix+model)
			continue
		}
		for f := range t {
			if !isCapabilityField(f) {
				out = append(out, capabilityPrefix+model+"."+f)
			}
		}
	}
	sort.Strings(out)
	return out
}

func unknownTaskDefaultKeys(v any) []string {
	m, ok := v.(map[string]any)
	if !ok {
		return []string{"tasks.defaults"}
	}
	var out []string
	for k := range m {
		if !taskKindRe.MatchString(k) {
			out = append(out, tasksDefaultsPrefix+k)
		}
	}
	sort.Strings(out)
	return out
}
