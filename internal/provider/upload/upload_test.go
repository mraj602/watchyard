package upload

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/outbox"
	"github.com/mraj602/watchyard/internal/provider"
	"github.com/mraj602/watchyard/internal/record"
)

func opts(t *testing.T, now time.Time) Options {
	dir := t.TempDir()
	return Options{StateDir: dir, OutboxDir: dir + "/outbox", MachineID: "m_test", Client: "wy/0.0.0-test", Now: now}
}

// queued returns the records in o's outbox, oldest first.
func queued(t *testing.T, o Options) []record.Record {
	t.Helper()
	b, err := outbox.New(o.OutboxDir).Read(outbox.Cursor{}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []record.Record
	for _, it := range b.Items {
		var r record.Record
		if err := json.Unmarshal(it.Raw, &r); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func TestStableID(t *testing.T) {
	a := provider.Account{Provider: provider.Agy, Key: "default", Email: " Me@Example.com"}
	b := a
	b.Email = "me@example.com"
	if StableID("m1", a) != StableID("m2", b) || !strings.HasPrefix(StableID("m1", a), "e") || len(StableID("m1", a)) != 17 {
		t.Fatalf("email id: %s %s", StableID("m1", a), StableID("m2", b))
	}
	if strings.Contains(StableID("m1", a), "example") {
		t.Fatal("email in the id")
	}
	u := provider.Account{Provider: provider.Grok, Key: "default", UserID: "123", Email: "x@y"}
	if id := StableID("m1", u); !strings.HasPrefix(id, "u") || id != StableID("m9", u) {
		t.Fatalf("user id: %s", id)
	}
	g := u
	g.Provider = provider.Agy
	if StableID("m1", g) == StableID("m1", u) {
		t.Fatal("providers share an id")
	}
	n := provider.Account{Provider: provider.Grok, Key: "default"}
	if id := StableID("m1", n); !strings.HasPrefix(id, "m") || id == StableID("m2", n) {
		t.Fatalf("machine id: %s", id)
	}
}

func TestUsageSendsChangesOnly(t *testing.T) {
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	o := opts(t, now)
	pct := 12.0
	reading := func(at time.Time, p float64) *provider.Reading {
		return &provider.Reading{Known: true, At: at, Raw: strings.Repeat("é", record.ProviderUsageMaxText),
			Windows: []provider.Window{{Key: "agy.gemini.5h", Group: "gemini", UsedPct: &p}}}
	}
	reps := []provider.Report{
		{ID: provider.Claude, Enabled: true, Installed: true, Accounts: []provider.AccountReport{
			{Account: provider.Account{Provider: provider.Claude, Key: "~/.claude", SignedIn: true}, Reading: reading(now, pct)}}},
		{ID: provider.Grok, Enabled: true, Installed: false, Accounts: []provider.AccountReport{
			{Account: provider.Account{Provider: provider.Grok, Key: "default", SignedIn: true}, Reading: reading(now, pct)}}},
		{ID: provider.Agy, Enabled: true, Installed: true, Models: []provider.Model{{ID: "gemini-3-pro"}}, Accounts: []provider.AccountReport{
			{Account: provider.Account{Provider: provider.Agy, Key: "default", UserID: "42", SignedIn: true},
				OpenURL: "https://example.test", Reading: reading(now, pct)},
			{Account: provider.Account{Provider: provider.Agy, Key: "other", SignedIn: false}, Reading: reading(now, pct)}}},
	}
	n, err := Usage(o, reps)
	if err != nil || n != 1 {
		t.Fatalf("first run: %d %v", n, err)
	}
	recs := queued(t, o)
	if len(recs) != 1 || recs[0].Kind != record.KindProviderUsage || record.SeatProvider(recs[0].Seat) != "agy" ||
		recs[0].Seat.Account != "agy:"+StableID("m_test", reps[2].Accounts[0].Account) {
		t.Fatalf("queued: %+v", recs)
	}
	var p record.ProviderUsagePayload
	if err := json.Unmarshal(recs[0].Payload, &p); err != nil || p.Reading == nil ||
		len(p.Reading.Raw) > record.ProviderUsageMaxText || !strings.HasPrefix(p.Reading.Raw, "é") || p.OpenURL != "https://example.test" {
		t.Fatalf("payload: %+v %v", p, err)
	}

	// The same reading a little later is not sent; a changed one is; an old one after UsageEvery.
	o.Now = now.Add(5 * time.Minute)
	reps[2].Accounts[0].Reading = reading(o.Now, pct)
	if n, _ := Usage(o, reps); n != 0 {
		t.Fatalf("unchanged reading sent: %d", n)
	}
	reps[2].Accounts[0].Reading = reading(o.Now, 30)
	if n, _ := Usage(o, reps); n != 1 {
		t.Fatalf("changed reading not sent: %d", n)
	}
	o.Now = o.Now.Add(UsageEvery)
	if n, _ := Usage(o, reps); n != 1 {
		t.Fatalf("stale reading not resent: %d", n)
	}
	if len(queued(t, o)) != 3 {
		t.Fatal("outbox count")
	}
}

func TestJobsSendsNewerOnly(t *testing.T) {
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	o := opts(t, now)
	oc := jobs.Outcome{RecordID: "job_up000001", Machine: "m_test", Provider: "grok", Account: "default", Model: "grok-4.7",
		TaskKind: "edit", Source: jobs.SourceLane, StartedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour), Verdict: jobs.Unknown}
	bad := oc
	bad.RecordID, bad.Provider = "job_up000002", "nope"
	n, err := Jobs(o, []jobs.Outcome{oc, bad, {RecordID: "job_noupdated"}})
	if n != 1 || err == nil {
		t.Fatalf("first run: %d %v", n, err)
	}
	if n, _ := Jobs(o, []jobs.Outcome{oc}); n != 0 {
		t.Fatalf("resent unchanged: %d", n)
	}
	oc.UpdatedAt = now
	oc.Verdicts = []jobs.VerdictEntry{{By: jobs.ByOwner, Verdict: jobs.Pass, At: now}}
	oc.Verdict = jobs.Pass
	if n, err := Jobs(o, []jobs.Outcome{oc}); n != 1 || err != nil {
		t.Fatalf("newer copy: %d %v", n, err)
	}
	recs := queued(t, o)
	if len(recs) != 2 || recs[1].Kind != record.KindJobOutcome || recs[1].Seat != nil {
		t.Fatalf("queued: %+v", recs)
	}
	var got jobs.Outcome
	if err := json.Unmarshal(recs[1].Payload, &got); err != nil || got.Verdict != jobs.Pass || len(got.Verdicts) != 1 ||
		got.Schema != jobs.Schema {
		t.Fatalf("payload: %+v %v", got, err)
	}
	if _, err := Jobs(Options{}, nil); err == nil {
		t.Fatal("empty options accepted")
	}
}
