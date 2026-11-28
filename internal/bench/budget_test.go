package bench

import (
	"errors"
	"math"
	"testing"
)

func TestBudgetCanStart(t *testing.T) {
	tests := []struct {
		name       string
		cap, spent float64
		est        float64
		wantErr    bool
	}{
		{name: "under", cap: 5, spent: 1, est: 3, wantErr: false},
		{name: "exact", cap: 5, spent: 2, est: 3, wantErr: false},
		{name: "zero est at cap", cap: 5, spent: 5, est: 0, wantErr: false},
		{name: "over", cap: 5, spent: 4, est: 2, wantErr: true},
		{name: "already over", cap: 1, spent: 2, est: 0, wantErr: true},
		{name: "within tolerance", cap: 5, spent: 0, est: 5 + 1e-10, wantErr: false},
		{name: "past tolerance", cap: 5, spent: 0, est: 5 + 1e-8, wantErr: true},
		{name: "on the tolerance edge", cap: 5, spent: 0, est: 5 + 1e-9, wantErr: false},
		{name: "negative est still under", cap: 1, spent: 1, est: -0.5, wantErr: false},
		{name: "zero cap exact", cap: 0, spent: 0, est: 0, wantErr: false},
		{name: "zero cap over", cap: 0, spent: 0, est: 1e-8, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := &Budget{Cap: tc.cap, Spent: tc.spent}
			err := b.CanStart(tc.est)
			if tc.wantErr {
				if !errors.Is(err, ErrSpendCap) {
					t.Fatalf("error %v, want ErrSpendCap", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if b.Spent != tc.spent || b.Cap != tc.cap {
				t.Fatalf("CanStart mutated budget: %+v", b)
			}
		})
	}
}

func TestBudgetFloatTenths(t *testing.T) {
	b := &Budget{Cap: 0.3, Spent: 0.1 + 0.1}
	if err := b.CanStart(0.1); err != nil {
		t.Fatal(err)
	}
	if err := b.CanStart(0.1 + 0.01); !errors.Is(err, ErrSpendCap) {
		t.Fatalf("error %v", err)
	}
}

func TestBudgetAddAndRemaining(t *testing.T) {
	b := &Budget{Cap: 5}
	b.Add(-1)
	b.Add(-0.01)
	if b.Spent != 0 || b.Remaining() != 5 {
		t.Fatalf("negative add: %+v remaining %v", b, b.Remaining())
	}
	b.Add(0)
	b.Add(1.25)
	b.Add(0.75)
	if b.Spent != 2 || b.Remaining() != 3 {
		t.Fatalf("after adds: %+v remaining %v", b, b.Remaining())
	}
	b.Add(10)
	if b.Spent != 12 || b.Remaining() != 0 {
		t.Fatalf("overspent: %+v remaining %v", b, b.Remaining())
	}
	if err := b.CanStart(0); !errors.Is(err, ErrSpendCap) {
		t.Fatalf("error %v", err)
	}

	zero := &Budget{}
	if zero.Remaining() != 0 {
		t.Fatalf("zero remaining %v", zero.Remaining())
	}
	zero.Add(1)
	if zero.Remaining() != 0 || zero.Spent != 1 {
		t.Fatalf("zero cap: %+v", zero)
	}

	neg := &Budget{Cap: -1, Spent: 0}
	if neg.Remaining() != 0 {
		t.Fatalf("negative cap remaining %v", neg.Remaining())
	}
	// A negative remainder from float dust stays at 0.
	dust := &Budget{Cap: 1, Spent: 1 + 1e-18}
	if dust.Remaining() != 0 || math.Signbit(dust.Remaining()) {
		t.Fatalf("dust remaining %v", dust.Remaining())
	}
}

func TestPlan(t *testing.T) {
	tasks := []Task{
		{Name: "a", EstCostUSD: 1},
		{Name: "b", EstCostUSD: 2.5},
	}
	one := []Target{{Provider: "claude", Model: "sonnet"}}
	two := []Target{
		{Provider: "claude", Model: "sonnet"},
		{Provider: "grok", Model: "grok-4"},
	}

	tests := []struct {
		name     string
		cap      float64
		tasks    []Task
		targets  []Target
		wantN    int
		wantTot  float64
		wantErr  bool
		wantCap  bool
		nilSuite bool
	}{
		{name: "nil suite", nilSuite: true, targets: one, wantErr: true},
		{name: "no targets", cap: 5, tasks: tasks, wantErr: true},
		{name: "no targets empty suite", cap: 5, wantErr: true},
		{name: "empty suite", cap: 5, targets: one},
		{name: "empty tasks slice", cap: 5, tasks: []Task{}, targets: two},
		{name: "under", cap: 10, tasks: tasks, targets: one, wantN: 2, wantTot: 3.5},
		{name: "exact", cap: 3.5, tasks: tasks, targets: one, wantN: 2, wantTot: 3.5},
		{name: "over", cap: 3, tasks: tasks, targets: one, wantN: 2, wantTot: 3.5, wantErr: true, wantCap: true},
		{name: "multi under", cap: 7, tasks: tasks, targets: two, wantN: 4, wantTot: 7},
		{name: "multi exact", cap: 7, tasks: tasks, targets: two, wantN: 4, wantTot: 7},
		{name: "multi over", cap: 6.9, tasks: tasks, targets: two, wantN: 4, wantTot: 7, wantErr: true, wantCap: true},
		{name: "zero cost at zero cap", cap: 0, tasks: []Task{{Name: "a"}}, targets: two, wantN: 2},
		{
			name:    "float dust under cap",
			cap:     0.3,
			tasks:   []Task{{Name: "a", EstCostUSD: 0.1}, {Name: "b", EstCostUSD: 0.1}, {Name: "c", EstCostUSD: 0.1}},
			targets: one,
			wantN:   3,
			wantTot: 0.3,
		},
		{
			name:    "float clearly over",
			cap:     0.3 - 1e-6,
			tasks:   []Task{{Name: "a", EstCostUSD: 0.1}, {Name: "b", EstCostUSD: 0.1}, {Name: "c", EstCostUSD: 0.1}},
			targets: one,
			wantN:   3,
			wantTot: 0.3,
			wantErr: true,
			wantCap: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var s *Suite
			if !tc.nilSuite {
				s = &Suite{SpendCapUSD: tc.cap, Tasks: tc.tasks}
			}
			runs, total, err := Plan(s, tc.targets)
			if tc.wantErr {
				if err == nil {
					t.Fatal("want error")
				}
				if tc.wantCap && !errors.Is(err, ErrSpendCap) {
					t.Fatalf("error %v, want ErrSpendCap", err)
				}
				if !tc.wantCap && errors.Is(err, ErrSpendCap) {
					t.Fatalf("error %v, want a non-cap error", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if len(runs) != tc.wantN {
				t.Fatalf("runs %d %+v, want %d", len(runs), runs, tc.wantN)
			}
			if math.Abs(total-tc.wantTot) > 1e-9 {
				t.Fatalf("total %v want %v", total, tc.wantTot)
			}
		})
	}
}

func TestPlanOrder(t *testing.T) {
	s := &Suite{
		SpendCapUSD: 100,
		Tasks: []Task{
			{Name: "a", EstCostUSD: 1},
			{Name: "b", EstCostUSD: 2.5},
		},
	}
	targets := []Target{
		{Provider: "claude", Model: "sonnet"},
		{Provider: "grok", Model: "grok-4"},
	}
	want := []Run{
		{Task: "a", Provider: "claude", Model: "sonnet", EstCostUSD: 1},
		{Task: "a", Provider: "grok", Model: "grok-4", EstCostUSD: 1},
		{Task: "b", Provider: "claude", Model: "sonnet", EstCostUSD: 2.5},
		{Task: "b", Provider: "grok", Model: "grok-4", EstCostUSD: 2.5},
	}
	runs, total, err := Plan(s, targets)
	if err != nil {
		t.Fatal(err)
	}
	if total != 7 {
		t.Fatalf("total %v", total)
	}
	if len(runs) != len(want) {
		t.Fatalf("runs %+v", runs)
	}
	for i := range want {
		if runs[i] != want[i] {
			t.Fatalf("run %d %+v want %+v", i, runs[i], want[i])
		}
	}

	s.SpendCapUSD = 1
	runs, total, err = Plan(s, targets)
	if !errors.Is(err, ErrSpendCap) {
		t.Fatalf("error %v", err)
	}
	if total != 7 || len(runs) != len(want) {
		t.Fatalf("over cap still returns runs: total %v runs %+v", total, runs)
	}
	for i := range want {
		if runs[i] != want[i] {
			t.Fatalf("run %d %+v", i, runs[i])
		}
	}
}
