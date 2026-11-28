package jobs

import (
	"sort"
	"time"
)

// DefaultMinSamples and DefaultWindow are the measure defaults ([tasks] min_samples, window).
const (
	DefaultMinSamples = 5
	DefaultWindow     = 30 * 24 * time.Hour
)

// Measurement is `wy job measure`: counts and medians per provider, model and task kind
// over a window. It holds numbers only: no ranking, no labels.
type Measurement struct {
	// Window is the window as configured ("30d"); Since..Until is what it covered.
	Window     string    `json:"window"`
	Since      time.Time `json:"since"`
	Until      time.Time `json:"until"`
	MinSamples int       `json:"min_samples"`
	Groups     []Group   `json:"groups"`
}

// Group is the jobs of one provider/model/task kind that started inside the window.
type Group struct {
	Provider string `json:"provider"`
	// Account is the provider account the jobs ran on ("default" when none was recorded).
	Account  string `json:"account,omitempty"`
	Model    string `json:"model"`
	TaskKind string `json:"task_kind"`
	// Jobs counts every job; N counts the judged ones (effective verdict not unknown).
	Jobs    int `json:"jobs"`
	N       int `json:"n"`
	Pass    int `json:"pass"`
	Fail    int `json:"fail"`
	Partial int `json:"partial"`
	// PassRate is Pass/N, null while N < MinSamples.
	PassRate *float64 `json:"pass_rate"`
	// Medians over the jobs that have the value; null when none has.
	MedianCostUSD   *float64 `json:"median_cost_usd"`
	MedianQuotaPct  *float64 `json:"median_quota_pct"`
	MedianDurationS *float64 `json:"median_duration_s"`
	// LaneN and BenchN split N by source.
	LaneN  int `json:"lane_n"`
	BenchN int `json:"bench_n"`
}

// MeasureOptions are the inputs of Measure; zero values take the defaults.
type MeasureOptions struct {
	Window      time.Duration
	WindowLabel string
	MinSamples  int
	Now         time.Time
}

// Measure aggregates records started in (Now-Window, Now]. Groups are sorted by
// provider, model and task kind (alphabetically; the order means nothing).
func Measure(records []Outcome, o MeasureOptions) Measurement {
	if o.Window <= 0 {
		o.Window = DefaultWindow
	}
	if o.WindowLabel == "" {
		o.WindowLabel = o.Window.String()
	}
	if o.MinSamples <= 0 {
		o.MinSamples = DefaultMinSamples
	}
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	m := Measurement{Window: o.WindowLabel, Since: o.Now.Add(-o.Window).UTC(), Until: o.Now.UTC(),
		MinSamples: o.MinSamples, Groups: []Group{}}
	type key struct{ p, a, m, k string }
	type acc struct {
		g                    Group
		cost, quota, seconds []float64
	}
	groups := map[key]*acc{}
	for _, r := range records {
		if !r.StartedAt.After(m.Since) || r.StartedAt.After(m.Until) {
			continue
		}
		acct := r.Account
		if acct == "" {
			acct = "default"
		}
		k := key{r.Provider, acct, r.Model, r.TaskKind}
		a := groups[k]
		if a == nil {
			a = &acc{g: Group{Provider: r.Provider, Account: acct, Model: r.Model, TaskKind: r.TaskKind}}
			groups[k] = a
		}
		a.g.Jobs++
		v := r.Verdict
		if v == "" {
			v = EffectiveVerdictOf(r.Source, r.Verdicts)
		}
		if v != Unknown {
			a.g.N++
			switch v {
			case Pass:
				a.g.Pass++
			case Fail:
				a.g.Fail++
			case Partial:
				a.g.Partial++
			}
			if r.Source == SourceBench {
				a.g.BenchN++
			} else {
				a.g.LaneN++
			}
		}
		if r.CostUSD != nil {
			a.cost = append(a.cost, *r.CostUSD)
		}
		if r.QuotaPct != nil {
			a.quota = append(a.quota, *r.QuotaPct)
		}
		if r.DurationMS > 0 {
			a.seconds = append(a.seconds, float64(r.DurationMS)/1000)
		}
	}
	for _, a := range groups {
		g := a.g
		if g.N >= o.MinSamples && g.N > 0 {
			rate := float64(g.Pass) / float64(g.N)
			g.PassRate = &rate
		}
		g.MedianCostUSD = median(a.cost)
		g.MedianQuotaPct = median(a.quota)
		g.MedianDurationS = median(a.seconds)
		m.Groups = append(m.Groups, g)
	}
	sort.Slice(m.Groups, func(i, j int) bool {
		a, b := m.Groups[i], m.Groups[j]
		if a.Provider != b.Provider {
			return a.Provider < b.Provider
		}
		if a.Account != b.Account {
			return a.Account < b.Account
		}
		if a.Model != b.Model {
			return a.Model < b.Model
		}
		return a.TaskKind < b.TaskKind
	})
	return m
}

func median(v []float64) *float64 {
	if len(v) == 0 {
		return nil
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	n := len(s)
	x := s[n/2]
	if n%2 == 0 {
		x = (s[n/2-1] + s[n/2]) / 2
	}
	return &x
}
