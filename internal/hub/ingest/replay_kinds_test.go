package ingest_test

import (
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/hub/ingest"
	"github.com/mraj602/watchyard/internal/hub/store"
	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/record"
)

// Machine details, leases, verdicts and job outcomes typed late: the newer fact stays, each
// is stored once, and typing them a second time changes nothing.
func TestTypeStoredKeepsNewerFacts(t *testing.T) {
	f := newFixture(t)
	m := "m_" + record.NewID(t0)
	d := f.device("laptop", m)
	const account, org = "3f1c0000-0000-4000-8000-000000000009", "3f1c0000-0000-4000-8000-00000000000a"
	old, now := t0.Add(-time.Hour), t0
	must := func(r *record.Record, err error) *record.Record {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	lease := func(at time.Time, id string) *record.Record {
		return must(record.NewAccountLease(record.Meta{Machine: m, Now: at, Seat: &record.Seat{Account: account, Org: org}},
			record.AccountLeasePayload{LeaseID: id, SessionID: "s1", Kind: record.LeaseAggressive, C5: 8, CF: 8, Strategy: "lanes",
				Folder: "~/.claude", Batch: record.NewID(at)}))
	}
	verdicts := func(at time.Time, strategy string) *record.Record {
		return must(record.NewAccountVerdicts(record.Meta{Machine: m, Now: at}, record.AccountVerdictsPayload{Strategy: strategy,
			Accounts: []record.AccountVerdict{{Account: account, Org: org, Kind: record.LeaseProtected, Eligible: true}}}))
	}
	outcome := func(at time.Time, id, model string) *record.Record {
		return outcomeRec(t, m, at, jobs.Outcome{Schema: jobs.Schema, RecordID: id, Provider: "grok", Model: model, Source: jobs.SourceLane,
			StartedAt: old, UpdatedAt: at})
	}
	f.now = now
	first, second := record.NewID(old), record.NewID(now)
	job, lone := record.NewID(old), record.NewID(old.Add(time.Second))
	f.ingest(d, info(t, m, old, "forward", 7), lease(old, first), verdicts(old, "lanes"), outcome(old, job, "old"), outcome(old, lone, "lone"))
	if n := f.count(`SELECT count(*) FROM record WHERE type_error IS NOT NULL`); n != 0 {
		t.Fatalf("%d records did not type", n)
	}
	untype := func(where string) {
		t.Helper()
		if err := f.st.Write(f.ctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE record SET typed = 0 ` + where)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	// As an older hub left them: stored, nothing typed.
	untype("")
	if err := f.st.Write(f.ctx, func(tx *store.Tx) error {
		for _, q := range []string{`DELETE FROM account_lease`, `DELETE FROM seat_verdict`, `DELETE FROM job_outcome`,
			`UPDATE machine SET info = NULL, info_at = NULL, held = 0`} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.ingest(d, info(t, m, now, "direct", 0), lease(now, second), verdicts(now, "drain"), outcome(now, job, "new"))

	replay := func() {
		t.Helper()
		var cur ingest.TypeCursor
		for done := false; !done; {
			var err error
			if done, err = ingest.TypeStoredStep(f.ctx, f.st, &cur, 2); err != nil {
				t.Fatal(err)
			}
		}
		if cur.Typed == 0 {
			t.Fatal("nothing was typed")
		}
	}
	check := func(when string) {
		t.Helper()
		for q, want := range map[string]int{
			`SELECT count(*) FROM record WHERE typed = 0`:                                              0,
			`SELECT count(*) FROM machine WHERE reach = 'direct' AND held = 0 AND info_at IS NOT NULL`: 1,
			`SELECT count(*) FROM account_lease`:                                                       2,
			`SELECT count(*) FROM seat_verdict WHERE strategy = 'drain'`:                               1,
			`SELECT count(*) FROM job_outcome`:                                                         2,
			`SELECT count(*) FROM job_outcome WHERE model IN ('new', 'lone')`:                          2,
		} {
			if n := f.count(q); n != want {
				t.Errorf("%s: %s = %d, want %d", when, q, n, want)
			}
		}
	}
	replay()
	check("first replay")
	// A hub that lost the mark types everything again.
	untype("")
	if err := f.st.Write(f.ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`DELETE FROM setting WHERE key = '` + store.SettingTypedKinds + `'`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	replay()
	check("second replay")
}
