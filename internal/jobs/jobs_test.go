package jobs

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func clock(start time.Time) func() time.Time {
	var mu sync.Mutex
	t := start
	return func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		t = t.Add(time.Second)
		return t
	}
}

func f64(v float64) *float64 { return &v }

func TestEffectiveVerdict(t *testing.T) {
	e := func(by, v string) VerdictEntry { return VerdictEntry{By: by, Verdict: v} }
	cases := []struct {
		name string
		in   []VerdictEntry
		want string
	}{
		{"none", nil, Unknown},
		{"self only", []VerdictEntry{e("self", Pass)}, Unknown},
		{"test only", []VerdictEntry{e("test", Pass)}, Partial},
		{"reviewer only", []VerdictEntry{e("reviewer:alice", Pass)}, Partial},
		{"both pass", []VerdictEntry{e("test", Pass), e("reviewer:alice", Pass)}, Pass},
		{"self fail ignored", []VerdictEntry{e("test", Pass), e("reviewer:alice", Pass), e("self", Fail)}, Pass},
		{"test fail", []VerdictEntry{e("test", Fail), e("reviewer:alice", Pass)}, Fail},
		{"one reviewer fails", []VerdictEntry{e("test", Pass), e("reviewer:alice", Pass), e("reviewer:bob", Fail)}, Fail},
		{"reviewer partial", []VerdictEntry{e("test", Pass), e("reviewer:alice", Partial)}, Partial},
		{"owner overrides fail", []VerdictEntry{e("test", Fail), e("reviewer:alice", Fail), e("owner", Pass)}, Pass},
		{"owner overrides pass", []VerdictEntry{e("test", Pass), e("reviewer:alice", Pass), e("owner", Fail)}, Fail},
	}
	for _, c := range cases {
		if got := EffectiveVerdict(c.in); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
	if ValidVerdictEntry("owner", Partial) == nil || ValidVerdictEntry("judge", Pass) == nil ||
		ValidVerdictEntry("reviewer:", Pass) == nil || ValidVerdictEntry("test", "maybe") == nil {
		t.Fatal("bad verdict entries accepted")
	}
}

func TestStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	s.Now = clock(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))
	o, err := s.Record(Outcome{Provider: "grok", Account: "default", Model: "grok-4.7", TaskKind: "db",
		Source: SourceLane, TokensIn: 10, CostUSD: f64(0.5)})
	if err != nil {
		t.Fatal(err)
	}
	if !IDRe.MatchString(o.RecordID) || o.Schema != Schema || o.Verdict != Unknown {
		t.Fatalf("recorded %+v", o)
	}
	if _, err := s.Record(Outcome{RecordID: o.RecordID, Provider: "grok", Source: SourceLane}); err == nil {
		t.Fatal("duplicate id accepted")
	}
	if _, err := s.Record(Outcome{Provider: "openai", Source: SourceLane}); err == nil {
		t.Fatal("unknown provider accepted")
	}
	u1 := o.UpdatedAt
	if _, err := s.AddVerdict(o.RecordID, VerdictEntry{By: "test", Verdict: Pass}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddVerdict(o.RecordID, VerdictEntry{By: "reviewer:alice", Verdict: Fail}); err != nil {
		t.Fatal(err)
	}
	got, err := s.AddVerdict(o.RecordID, VerdictEntry{By: "reviewer:alice", Verdict: Pass})
	if err != nil {
		t.Fatal(err)
	}
	if got.Verdict != Pass || len(got.Verdicts) != 2 || !got.UpdatedAt.After(u1) {
		t.Fatalf("after verdicts %+v", got)
	}
	up, err := s.Update(o.RecordID, func(x *Outcome) error { x.DurationMS = 4000; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if up.Verdict != Pass || up.DurationMS != 4000 || !up.UpdatedAt.After(got.UpdatedAt) {
		t.Fatalf("after update %+v", up)
	}
	// A fresh read folds the same thing.
	back, err := Open(dir).Get(o.RecordID)
	if err != nil {
		t.Fatal(err)
	}
	if back.Verdict != Pass || back.DurationMS != 4000 || !back.UpdatedAt.Equal(up.UpdatedAt) || len(back.Verdicts) != 2 {
		t.Fatalf("re-read %+v", back)
	}
	// A torn last line is skipped.
	f, _ := os.OpenFile(s.path(), os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString(`{"kind":"outcome","outcome":{"record_id":`)
	f.Close()
	l, err := Open(dir).List()
	if err != nil || len(l) != 1 {
		t.Fatalf("list after torn line: %v %v", l, err)
	}
	if _, err := s.AddVerdict("nope-nope-nope", VerdictEntry{By: "test", Verdict: Pass}); err == nil {
		t.Fatal("verdict on a missing job accepted")
	}
	b, _ := os.ReadFile(s.path())
	if n := strings.Count(string(b), "\n"); n != 5 {
		t.Fatalf("want 5 appended lines, got %d", n)
	}
}

func TestStoreConcurrent(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := Open(dir).Record(Outcome{Provider: "agy", Source: SourceBench}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	l, err := Open(dir).List()
	if err != nil || len(l) != 20 {
		t.Fatalf("got %d records, err %v", len(l), err)
	}
}

func TestMeasure(t *testing.T) {
	now := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	mk := func(model, kind, src, verdict string, age time.Duration, cost float64, ms int64) Outcome {
		return Outcome{Provider: "grok", Model: model, TaskKind: kind, Source: src, Verdict: verdict,
			StartedAt: now.Add(-age), CostUSD: f64(cost), DurationMS: ms}
	}
	var rs []Outcome
	// grok-4.7/db: 5 judged in window (3 lane, 2 bench), 1 unjudged, 1 outside the window.
	rs = append(rs,
		mk("grok-4.7", "db", SourceLane, Pass, day, 1, 1000),
		mk("grok-4.7", "db", SourceLane, Pass, 2*day, 2, 2000),
		mk("grok-4.7", "db", SourceLane, Fail, 3*day, 3, 3000),
		mk("grok-4.7", "db", SourceBench, Partial, 4*day, 4, 4000),
		mk("grok-4.7", "db", SourceBench, Pass, 5*day, 5, 5000),
		mk("grok-4.7", "db", SourceLane, Unknown, 6*day, 6, 6000),
		mk("grok-4.7", "db", SourceLane, Fail, 31*day, 100, 100000),
	)
	// grok-4.6/db: 4 judged, under min_samples.
	for i := 0; i < 4; i++ {
		rs = append(rs, mk("grok-4.6", "db", SourceLane, Pass, day, 1, 0))
	}
	m := Measure(rs, MeasureOptions{Window: 30 * day, WindowLabel: "30d", Now: now})
	if m.MinSamples != 5 || m.Window != "30d" || len(m.Groups) != 2 {
		t.Fatalf("measure %+v", m)
	}
	g46, g47 := m.Groups[0], m.Groups[1]
	if g46.Model != "grok-4.6" || g46.N != 4 || g46.PassRate != nil || g46.MedianDurationS != nil {
		t.Fatalf("under min_samples: %+v", g46)
	}
	if g47.Jobs != 6 || g47.N != 5 || g47.Pass != 3 || g47.Fail != 1 || g47.Partial != 1 ||
		g47.LaneN != 3 || g47.BenchN != 2 {
		t.Fatalf("counts: %+v", g47)
	}
	if g47.PassRate == nil || *g47.PassRate != 0.6 {
		t.Fatalf("pass rate: %v", g47.PassRate)
	}
	if *g47.MedianCostUSD != 3.5 || *g47.MedianDurationS != 3.5 || g47.MedianQuotaPct != nil {
		t.Fatalf("medians: %v %v %v", *g47.MedianCostUSD, *g47.MedianDurationS, g47.MedianQuotaPct)
	}
	// A shorter window drops the older jobs.
	m = Measure(rs, MeasureOptions{Window: 2*day + time.Hour, Now: now})
	for _, g := range m.Groups {
		if g.Model == "grok-4.7" && (g.Jobs != 2 || g.N != 2 || g.PassRate != nil) {
			t.Fatalf("2d window: %+v", g)
		}
	}
	// min_samples is configurable.
	m = Measure(rs, MeasureOptions{Window: 30 * day, MinSamples: 4, Now: now})
	if m.Groups[0].PassRate == nil || *m.Groups[0].PassRate != 1 {
		t.Fatalf("min_samples 4: %+v", m.Groups[0])
	}
}
