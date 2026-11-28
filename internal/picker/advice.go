package picker

import (
	"fmt"
	"io"
	"strconv"
)

// Advice is the facts `wy account next --task-kind <k>` adds to its output: what this
// machine has measured for each provider and model on one kind of task. Quality is never
// judged here; the options are listed in a fixed order, not ranked.
type Advice struct {
	TaskKind   string         `json:"task_kind"`
	Window     string         `json:"window"`
	MinSamples int            `json:"min_samples"`
	Quality    string         `json:"quality"`
	SortedBy   string         `json:"sorted_by"`
	Options    []AdviceOption `json:"options"`
	// Launched names the provider whose run `--provider ... --exec` started, if any.
	Launched string `json:"launched,omitempty"`
}

// AdviceOption is one provider, account and model. N is the judged jobs; PassRate is null under
// min_samples; Room is the remaining percent of the tightest plan window where known.
type AdviceOption struct {
	Provider      string   `json:"provider"`
	Account       string   `json:"account"`
	Model         string   `json:"model"`
	N             int      `json:"n"`
	PassRate      *float64 `json:"pass_rate"`
	MedianCostUSD *float64 `json:"median_cost_usd"`
	MedianMinutes *float64 `json:"median_minutes"`
	LaneN         int      `json:"lane_n"`
	BenchN        int      `json:"bench_n"`
	Room          *float64 `json:"room_pct"`
}

// AdviceSortedBy is the fixed order of Advice.Options.
const AdviceSortedBy = "provider, account, model"

// WriteAdvice prints the advice as plain lines.
func WriteAdvice(w io.Writer, a *Advice) {
	if a == nil {
		return
	}
	fmt.Fprintf(w, "measured for task kind %s (last %s; pass rate needs %d judged jobs; quality unknown):\n",
		a.TaskKind, a.Window, a.MinSamples)
	for _, o := range a.Options {
		fmt.Fprintf(w, "  %s/%s/%s  n=%d (lane %d, bench %d)  pass rate %s  median cost %s  median time %s  room %s\n",
			o.Provider, dashStr(o.Account), dashStr(o.Model), o.N, o.LaneN, o.BenchN, num(o.PassRate, 2, ""), num(o.MedianCostUSD, 4, "$"),
			num(o.MedianMinutes, 1, "")+unit(o.MedianMinutes, " min"), num(o.Room, 0, "")+unit(o.Room, "%"))
	}
}

func dashStr(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func unit(v *float64, u string) string {
	if v == nil {
		return ""
	}
	return u
}

func num(v *float64, prec int, prefix string) string {
	if v == nil {
		return "-"
	}
	return prefix + strconv.FormatFloat(*v, 'f', prec, 64)
}
