package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/hub/auth"
	"github.com/mraj602/watchyard/internal/hub/store"
	"github.com/mraj602/watchyard/internal/jobs"
)

// GET /v1/fit is `wy job measure` over every machine's job outcomes (record.md 4.15,
// docs/providers.md): counts and medians per provider, model and task kind, in the
// jobs.Measurement shape. ?task_kind= and ?provider= narrow it; ?window= is "<n>d" or a Go
// duration (30d by default, at most fitMaxWindow); ?min_samples= is the count below which
// pass_rate stays null (5 by default). Scopes read or write.
func init() {
	Register("GET", "/v1/fit", func(s *Server) http.Handler { return http.HandlerFunc(s.fit) })
}

// fitMaxWindow bounds ?window=.
const fitMaxWindow = 366 * 24 * time.Hour

func (s *Server) fit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	window, label := jobs.DefaultWindow, "30d"
	if v := q.Get("window"); v != "" {
		d, err := config.ParseTaskWindow(v)
		if err != nil || d > fitMaxWindow {
			auth.WriteError(w, http.StatusBadRequest, "bad_request", "window must be a number of days (30d) or a duration, at most 366d")
			return
		}
		window, label = d, v
	}
	minSamples := jobs.DefaultMinSamples
	if v := q.Get("min_samples"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 10000 {
			auth.WriteError(w, http.StatusBadRequest, "bad_request", "min_samples must be a whole number from 1 to 10000")
			return
		}
		minSamples = n
	}
	now := s.now()
	outcomes, err := s.store.JobOutcomes(r.Context(), store.JobOutcomeFilter{Provider: q.Get("provider"),
		TaskKind: q.Get("task_kind"), Since: now.Add(-window)})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, jobs.Measure(outcomes, jobs.MeasureOptions{Window: window, WindowLabel: label,
		MinSamples: minSamples, Now: now}))
}
