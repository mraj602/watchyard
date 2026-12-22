package bench

import (
	"errors"
	"fmt"
)

// ErrSpendCap is returned when a start or a plan would pass the spend cap.
var ErrSpendCap = errors.New("spend cap exceeded")

// spendTol is how far over the cap still counts as equal, so float dust does not trip it.
const spendTol = 1e-9

// Budget tracks estimated spend against a cap.
type Budget struct {
	Cap   float64
	Spent float64
}

// CanStart reports whether est more spend still fits in the cap.
// Spent+est may pass the cap by at most spendTol.
func (b *Budget) CanStart(est float64) error {
	if b.Spent+est > b.Cap+spendTol {
		return fmt.Errorf("spent %g + est %g exceeds cap %g: %w", b.Spent, est, b.Cap, ErrSpendCap)
	}
	return nil
}

// Add records cost. A negative cost is ignored.
func (b *Budget) Add(cost float64) {
	if cost < 0 {
		return
	}
	b.Spent += cost
}

// Remaining is the unused part of the cap, or 0 when spend has passed it.
func (b *Budget) Remaining() float64 {
	if r := b.Cap - b.Spent; r > 0 {
		return r
	}
	return 0
}

// Run is one planned task execution on one provider model.
type Run struct {
	Task       string
	Provider   string
	Model      string
	EstCostUSD float64
}

// Target is a provider and model to run each task on.
type Target struct {
	Provider string
	Model    string
}

// Plan builds one run per task and target, tasks first, then targets.
// It returns the runs and their estimated total. When the total exceeds
// s.SpendCapUSD it still returns both, plus an error wrapping ErrSpendCap.
// No targets is an error. A suite with no tasks yields no runs and a nil error.
func Plan(s *Suite, targets []Target) ([]Run, float64, error) {
	if s == nil {
		return nil, 0, errors.New("plan: nil suite")
	}
	if len(targets) == 0 {
		return nil, 0, errors.New("plan: no targets")
	}
	if len(s.Tasks) == 0 {
		return nil, 0, nil
	}
	runs := make([]Run, 0, len(s.Tasks)*len(targets))
	var total float64
	for _, task := range s.Tasks {
		for _, tg := range targets {
			runs = append(runs, Run{
				Task:       task.Name,
				Provider:   tg.Provider,
				Model:      tg.Model,
				EstCostUSD: task.EstCostUSD,
			})
			total += task.EstCostUSD
		}
	}
	if total > s.SpendCapUSD+spendTol {
		return runs, total, fmt.Errorf("estimated total %g exceeds spend cap %g: %w", total, s.SpendCapUSD, ErrSpendCap)
	}
	return runs, total, nil
}
