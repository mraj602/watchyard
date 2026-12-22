package hook

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/clientenv"
	"github.com/mraj602/watchyard/internal/jobs"
)

// markJob keeps the duration of a Claude job current: on Stop, when $WY_JOB_ID names a
// claude record in <state>/jobs (made with `wy job record --id`), its duration becomes the
// time since it started. Token usage is not filled in here (it would mean scanning the
// transcript inside the hook's budget). It never fails the hook.
func markJob(env *clientenv.Env, getenv func(string) string, event string, now time.Time) {
	if event != "Stop" {
		return
	}
	id := strings.TrimSpace(getenv("WY_JOB_ID"))
	if id == "" || !jobs.IDRe.MatchString(id) {
		return
	}
	s := jobs.Open(env.Dirs.State.Path)
	if _, err := os.Stat(filepath.Join(s.Dir, "outcomes.jsonl")); err != nil {
		return // no jobs recorded on this machine: nothing to update, nothing created
	}
	_, err := s.Update(id, func(o *jobs.Outcome) error {
		if o.Provider != "claude" {
			return errSkipJob
		}
		if d := now.Sub(o.StartedAt).Milliseconds(); d > o.DurationMS {
			o.DurationMS = d
			return nil
		}
		return errSkipJob
	})
	if err != nil && !errors.Is(err, errSkipJob) && !errors.Is(err, jobs.ErrNotFound) {
		logError(env, getenv, event, fmt.Errorf("job %s: %w", id, err))
	}
}

var errSkipJob = errors.New("job left as is")
