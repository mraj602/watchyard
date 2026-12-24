package hook

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/agycli"
	"github.com/mraj602/watchyard/internal/clientenv"
	"github.com/mraj602/watchyard/internal/codexcli"
	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/grokcli"
	"github.com/mraj602/watchyard/internal/jobs"
)

// maxProviderKinds caps how many task kinds the providers line names.
const maxProviderKinds = 6

// ProvidersLine is the one short factual line [hook] providers_line (on by default) adds at
// SessionStart, saying which other CLIs are available for simple work (`wy account next` lists them) and pointing at `wy fit` and the providers skill for the matrix: the
// providers that are enabled and installed here and, per task kind with judged jobs, each provider's pass rate (left
// out under min_samples) and the number of judged jobs. It is "" when that is Claude
// alone. It reads only <state>/jobs (and looks for the other programs) and says nothing
// about quality.
func ProvidersLine(env *clientenv.Env, now time.Time) string {
	cfg := env.Config
	var on []string
	for _, id := range config.ProviderIDs {
		if p := cfg.Provider(id); p.Enabled && providerInstalled(id, p.Bin) {
			on = append(on, id)
		}
	}
	if len(on) < 2 {
		return ""
	}
	line := "Providers on this machine: " + strings.Join(on, ", ") + "."
	label := cfg.Tasks.Window
	if label == "" {
		label = "30d"
	}
	if w, err := config.ParseTaskWindow(label); err == nil {
		if recs, err := jobs.Open(env.Dirs.State.Path).List(); err == nil {
			m := jobs.Measure(recs, jobs.MeasureOptions{Window: w, WindowLabel: label, MinSamples: int(cfg.Tasks.MinSamples), Now: now})
			if s := providerFacts(m, on); s != "" {
				line += " Measured in the last " + m.Window + " (judged jobs): " + s + "."
			}
		}
	}
	others := on[1:] // Claude is first whenever its provider is on
	if on[0] != "claude" {
		others = on
	}
	names, verb := others[len(others)-1], "is"
	if n := len(others); n > 1 {
		names, verb = strings.Join(others[:n-1], ", ")+" and "+names, "are"
	}
	line += " Claude is the pick; " + names + " " + verb + " never picked automatically but " + verb + " available for simple or short work:" +
		" `wy account next` lists them with limits, models and run commands."
	return line + " What each is good at, per account and task kind: `wy fit` (providers skill)."
}

// providerInstalled reports whether provider id's CLI is on this machine: its configured bin,
// else where `wy providers` finds it. Claude is (this is its hook). It runs nothing.
func providerInstalled(id, bin string) bool {
	if id == "claude" {
		return true
	}
	if bin != "" {
		fi, err := os.Stat(bin)
		return err == nil && !fi.IsDir()
	}
	home, _ := os.UserHomeDir()
	var err error
	switch id {
	case "grok":
		_, err = grokcli.Locate(home)
	case "agy":
		_, err = agycli.Locate(home)
	case "codex":
		_, err = codexcli.Locate(home)
	}
	return err == nil
}

// providerFacts is "kind: provider 0.80 n=9, provider n=3; kind2: ..." from the groups.
func providerFacts(m jobs.Measurement, enabled []string) string {
	type cell struct{ n, pass int }
	byKind := map[string]map[string]*cell{}
	for _, g := range m.Groups {
		if g.TaskKind == "" || g.N == 0 || !hasString(enabled, g.Provider) {
			continue
		}
		if byKind[g.TaskKind] == nil {
			byKind[g.TaskKind] = map[string]*cell{}
		}
		c := byKind[g.TaskKind][g.Provider]
		if c == nil {
			c = &cell{}
			byKind[g.TaskKind][g.Provider] = c
		}
		c.n += g.N
		c.pass += g.Pass
	}
	kinds := make([]string, 0, len(byKind))
	for k := range byKind {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	if len(kinds) > maxProviderKinds {
		kinds = kinds[:maxProviderKinds]
	}
	var parts []string
	for _, k := range kinds {
		var cells []string
		for _, p := range enabled {
			c := byKind[k][p]
			if c == nil {
				continue
			}
			if c.n >= m.MinSamples {
				cells = append(cells, fmt.Sprintf("%s %.2f n=%d", p, float64(c.pass)/float64(c.n), c.n))
			} else {
				cells = append(cells, fmt.Sprintf("%s n=%d", p, c.n))
			}
		}
		parts = append(parts, k+": "+strings.Join(cells, ", "))
	}
	return strings.Join(parts, "; ")
}

func hasString(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
