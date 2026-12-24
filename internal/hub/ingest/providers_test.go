package ingest_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/hub/ingest"
	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/provider"
	"github.com/mraj602/watchyard/internal/record"
)

func seatProvider(f *fixture, account string) (string, string) {
	f.t.Helper()
	var id, p string
	if err := f.st.R().QueryRow(`SELECT id, provider FROM seat WHERE account_uuid = ?`, account).Scan(&id, &p); err != nil {
		f.t.Fatalf("seat %s: %v", account, err)
	}
	return id, p
}

// A seat record as every machine before v26 sent it (no provider anywhere) still makes a
// Claude seat; so does one that names a provider without being keyed for it.
func TestOldShapeSeatRecordIsClaude(t *testing.T) {
	f := newFixture(t)
	m := "m_" + record.NewID(t0)
	d := f.device("laptop", m)
	hookOn := func(seat *record.Seat) *record.Record {
		p, _ := json.Marshal(map[string]any{"session_id": "s-" + record.NewID(t0), "hook_event_name": "SessionStart", "cwd": "/home/u/p"})
		r, err := record.NewHookEvent(record.Meta{Machine: m, Slot: "~/.claude", Client: "wy/0.5.0", Now: t0, Seat: seat}, p, record.HookOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	b, _ := json.Marshal("grok")
	f.ingest(d,
		hookOn(&record.Seat{Account: "3f1c0000-0000-4000-8000-000000000001", Org: "org-1", Src: "claude_json"}),
		hookOn(&record.Seat{Account: "3f1c0000-0000-4000-8000-000000000002", Org: "org-1", Extra: record.Extra{"provider": b}}))
	for _, a := range []string{"3f1c0000-0000-4000-8000-000000000001", "3f1c0000-0000-4000-8000-000000000002"} {
		if _, p := seatProvider(f, a); p != "claude" {
			t.Errorf("%s: provider %q", a, p)
		}
	}
}

func (f *fixture) count(q string) int {
	f.t.Helper()
	var n int
	if err := f.st.R().QueryRow(q).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func usageRec(t *testing.T, m string, at time.Time, seat *record.Seat, p record.ProviderUsagePayload) *record.Record {
	t.Helper()
	r, err := record.NewProviderUsage(record.Meta{Machine: m, Client: "wy/0.6.0", Now: at}, seat, p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// provider_usage makes a non-Claude seat keyed "<provider>:<id>" and keeps its newest
// reading, model list and https link; an older reading never replaces a newer one.
func TestProviderUsageMakesSeat(t *testing.T) {
	f := newFixture(t)
	m := "m_" + record.NewID(t0)
	d := f.device("laptop", m)
	var changes []ingest.Changes
	f.ing.OnChange = func(c ingest.Changes) { changes = append(changes, c) }
	used := 40.0
	reset := t0.Add(3 * time.Hour)
	seat := record.ProviderSeat("agy", "u0123456789abcdef")
	p := record.ProviderUsagePayload{Provider: "agy", Account: "default", Label: "agy", Colour: "#AA00CC",
		OpenURL: "https://agy.example/usage", Models: []provider.Model{{ID: "gemini-3-pro"}},
		Reading: &provider.Reading{Known: true, Source: "cache", At: t0, Windows: []provider.Window{
			{Key: "agy.gemini.5h", Group: "gemini", Span: "5h", UsedPct: &used, ResetsAt: &reset}}}}
	f.ingest(d, usageRec(t, m, t0, seat, p))
	id, prov := seatProvider(f, "agy:u0123456789abcdef")
	if prov != "agy" {
		t.Fatalf("provider %q", prov)
	}
	var org, url, models, label, colour string
	var at int64
	if err := f.st.R().QueryRow(`SELECT org_uuid, open_url, models_json, reading_at, label, colour FROM seat WHERE id = ?`, id).
		Scan(&org, &url, &models, &at, &label, &colour); err != nil {
		t.Fatal(err)
	}
	if org != "agy" || url != p.OpenURL || models != `[{"id":"gemini-3-pro"}]` || at != t0.UnixMilli() || label != "agy" || colour != "#aa00cc" {
		t.Fatalf("seat: %s %s %s %d %s %s", org, url, models, at, label, colour)
	}
	if len(changes) == 0 || !changes[len(changes)-1].Seats[id] {
		t.Fatalf("no seat change: %+v", changes)
	}
	if n := f.count(`SELECT count(*) FROM limit_sample`); n != 0 {
		t.Fatalf("%d limit_sample rows", n)
	}

	// An older reading, and a link that is not https, change nothing.
	older := p
	older.OpenURL = "javascript:alert(1)"
	older.Reading = &provider.Reading{Known: true, At: t0.Add(-time.Hour)}
	f.ingest(d, usageRec(t, m, t0, seat, older))
	if err := f.st.R().QueryRow(`SELECT open_url, reading_at FROM seat WHERE id = ?`, id).Scan(&url, &at); err != nil || url != p.OpenURL || at != t0.UnixMilli() {
		t.Fatalf("older reading stored: %s %d %v", url, at, err)
	}

	// A seat not keyed for the payload's provider is kept untyped and makes no agy seat.
	seats := f.count(`SELECT count(*) FROM seat WHERE provider = 'agy'`)
	bad := record.New(record.KindProviderUsage, record.Meta{Machine: m, Client: "wy/0.6.0", Now: t0,
		Seat: &record.Seat{Account: "3f1c0000-0000-4000-8000-000000000009", Org: "org-1"}})
	_ = bad.SetPayload(p)
	rep, err := f.ing.Ingest(f.ctx, d, body(t, bad), nil)
	if err != nil || len(rep.Rejected) != 0 {
		t.Fatalf("unkeyed seat: %+v %v", rep, err)
	}
	if n := f.count(`SELECT count(*) FROM record WHERE id = '` + bad.ID + `' AND typed = 0 AND type_error IS NOT NULL`); n != 1 {
		t.Fatalf("unkeyed seat record not kept untyped: %d", n)
	}
	if n := f.count(`SELECT count(*) FROM seat WHERE provider = 'agy'`); n != seats {
		t.Fatalf("unkeyed seat made an agy seat: %d", n)
	}
}

// The web windows of a grok account (label, remaining, total) are stored whole on the seat.
func TestProviderUsageKeepsWebWindows(t *testing.T) {
	f := newFixture(t)
	m := "m_" + record.NewID(t0)
	d := f.device("laptop", m)
	used, rem, tot := 12.0, int64(8), int64(10)
	reset := t0.Add(80 * time.Minute)
	seat := record.ProviderSeat("grok", "u-web")
	p := record.ProviderUsagePayload{Provider: "grok", Account: "default", Reading: &provider.Reading{Known: true, Source: provider.SourceWeb, At: t0,
		Windows: []provider.Window{{Key: "grok.web.grok4.2h", Label: "grok.com limits · Grok 4 (2h)", Span: "2h", UsedPct: &used, ResetsAt: &reset, Remaining: &rem, Total: &tot}}}}
	f.ingest(d, usageRec(t, m, t0, seat, p))
	id, _ := seatProvider(f, "grok:u-web")
	var raw string
	if err := f.st.R().QueryRow(`SELECT reading_json FROM seat WHERE id = ?`, id).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var got provider.Reading
	if err := json.Unmarshal([]byte(raw), &got); err != nil || got.Source != "web" || len(got.Windows) != 1 {
		t.Fatalf("%s %v", raw, err)
	}
	w := got.Windows[0]
	if w.Label != "grok.com limits · Grok 4 (2h)" || *w.Remaining != 8 || *w.Total != 10 || *w.UsedPct != 12 {
		t.Fatalf("window %+v", w)
	}
}

func outcomeRec(t *testing.T, m string, at time.Time, o jobs.Outcome) *record.Record {
	t.Helper()
	b, _ := json.Marshal(o)
	r, err := record.NewJobOutcome(record.Meta{Machine: m, Client: "wy/0.6.0", Now: at}, b)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// job_outcome: a resend is a no-op, a newer updated_at replaces the row, and the hub folds
// the verdict from the entries (an owner entry wins) whatever the record's own verdict says.
func TestJobOutcomeIdempotentAndVerdictUpdate(t *testing.T) {
	f := newFixture(t)
	m := "m_" + record.NewID(t0)
	d := f.device("laptop", m)
	fits := 0
	f.ing.OnChange = func(c ingest.Changes) {
		if c.Fit {
			fits++
		}
	}
	o := jobs.Outcome{Schema: jobs.Schema, RecordID: "job_" + record.NewID(t0)[:20], Machine: m, Provider: "grok",
		Model: "grok-4", TaskKind: "fix", Source: jobs.SourceLane, StartedAt: t0.Add(-time.Hour),
		UpdatedAt: t0.Add(-30 * time.Minute), Verdict: jobs.Pass, // a wrong verdict: entries rule
		Verdicts: []jobs.VerdictEntry{{By: jobs.ByTest, Verdict: jobs.Pass, At: t0.Add(-40 * time.Minute)}}}
	verdict := func() (string, string) {
		var v string
		var by *string
		if err := f.st.R().QueryRow(`SELECT verdict, verdict_by FROM job_outcome WHERE record_id = ?`, o.RecordID).Scan(&v, &by); err != nil {
			t.Fatal(err)
		}
		if by == nil {
			return v, ""
		}
		return v, *by
	}
	first := outcomeRec(t, m, t0, o)
	f.ingest(d, first)
	want := jobs.EffectiveVerdict(o.Verdicts)
	if v, _ := verdict(); v != want || fits != 1 {
		t.Fatalf("first: verdict %s (want %s), fits %d", v, want, fits)
	}
	// The same record again (a duplicate) and the same outcome in a new record: no change.
	f.ingest(d, first)
	f.ingest(d, outcomeRec(t, m, t0, o))
	if n := f.count(`SELECT count(*) FROM job_outcome`); n != 1 || fits != 1 {
		t.Fatalf("resend: %d rows, fits %d", n, fits)
	}
	// The owner fails it later: the newer copy replaces the row.
	o.Verdicts = append(o.Verdicts, jobs.VerdictEntry{By: jobs.ByOwner, Verdict: jobs.Fail, At: t0.Add(-10 * time.Minute)})
	o.UpdatedAt = t0.Add(-10 * time.Minute)
	f.ingest(d, outcomeRec(t, m, t0, o))
	if v, by := verdict(); v != jobs.Fail || by != jobs.ByOwner || fits != 2 {
		t.Fatalf("owner verdict: %s by %s, fits %d", v, by, fits)
	}
	var vj string
	if err := f.st.R().QueryRow(`SELECT verdicts_json FROM job_outcome WHERE record_id = ?`, o.RecordID).Scan(&vj); err != nil {
		t.Fatal(err)
	}
	var entries []jobs.VerdictEntry
	if err := json.Unmarshal([]byte(vj), &entries); err != nil || len(entries) != 2 {
		t.Fatalf("verdicts_json %s: %v", vj, err)
	}
	// An older copy arriving late changes nothing.
	stale := o
	stale.Verdicts = o.Verdicts[:1]
	stale.UpdatedAt = t0.Add(-20 * time.Minute)
	f.ingest(d, outcomeRec(t, m, t0, stale))
	if v, _ := verdict(); v != jobs.Fail || fits != 2 {
		t.Fatalf("stale copy applied: %s, fits %d", v, fits)
	}
	// A bad outcome is kept untyped and makes no job_outcome row.
	bad := o
	bad.RecordID, bad.Provider = "job_bad00000", "nope"
	br := outcomeRec(t, m, t0, bad)
	rep, err := f.ing.Ingest(f.ctx, d, body(t, br), nil)
	if err != nil || len(rep.Rejected) != 0 {
		t.Fatalf("bad outcome: %+v %v", rep, err)
	}
	if n := f.count(`SELECT count(*) FROM record WHERE id = '` + br.ID + `' AND typed = 0 AND type_error IS NOT NULL`); n != 1 {
		t.Fatalf("bad outcome record not kept untyped: %d", n)
	}
	if n := f.count(`SELECT count(*) FROM job_outcome WHERE record_id = 'job_bad00000'`); n != 0 {
		t.Fatalf("bad outcome stored: %d", n)
	}
}

// A reading dated in the future (a clock that runs ahead) does not block the later ones.
func TestProviderUsageFutureReading(t *testing.T) {
	f := newFixture(t)
	m := "m_" + record.NewID(t0)
	d := f.device("laptop", m)
	seat := record.ProviderSeat("agy", "u0123456789abcdef")
	send := func(at, ts time.Time, source string) {
		f.ingest(d, usageRec(t, m, ts, seat, record.ProviderUsagePayload{Provider: "agy", Account: "default",
			Reading: &provider.Reading{Known: true, Source: source, At: at}}))
	}
	send(t0.Add(30*24*time.Hour), t0, "ahead")
	send(t0.Add(time.Minute), t0.Add(time.Minute), "right")
	var reading string
	var at int64
	if err := f.st.R().QueryRow(`SELECT reading_json, reading_at FROM seat WHERE provider = 'agy'`).Scan(&reading, &at); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(reading, `"right"`) || at != t0.Add(time.Minute).UnixMilli() {
		t.Fatalf("a future reading blocked the next: %s %d", reading, at)
	}
}

// A codex account and job need no schema change: the seat is marked codex and the job row
// is typed.
func TestCodexRecordsAreTyped(t *testing.T) {
	f := newFixture(t)
	m := "m_" + record.NewID(t0)
	d := f.device("laptop", m)
	used := 12.0
	seat := record.ProviderSeat("codex", "u0123456789abcdef")
	f.ingest(d, usageRec(t, m, t0, seat, record.ProviderUsagePayload{Provider: "codex", Account: "default",
		Reading: &provider.Reading{Known: true, At: t0, Windows: []provider.Window{{Key: "codex.5h", Span: "5h", UsedPct: &used}}}}))
	if _, prov := seatProvider(f, "codex:u0123456789abcdef"); prov != "codex" {
		t.Fatalf("provider %q", prov)
	}
	f.ingest(d, outcomeRec(t, m, t0, jobs.Outcome{Schema: jobs.Schema, RecordID: "job_" + record.NewID(t0)[:20], Machine: m,
		Provider: "codex", Source: jobs.SourceLane, StartedAt: t0, UpdatedAt: t0}))
	if n := f.count(`SELECT count(*) FROM job_outcome WHERE provider = 'codex'`); n != 1 {
		t.Fatalf("%d codex jobs", n)
	}
}
