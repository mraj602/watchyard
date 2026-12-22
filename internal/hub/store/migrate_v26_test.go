package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/jobs"
)

// A v25 hub opens with this build and applies only 0026: its seats stay, every one of them
// a Claude seat, and job_outcome is new and empty.
func TestMigrateFromV25Provider(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hub.db")
	seedAt(t, 25, path,
		`INSERT INTO account (uuid, email, first_seen, last_seen) VALUES ('acct-1', 'a@example.com', 1, 1)`,
		`INSERT INTO org (uuid, first_seen, last_seen) VALUES ('org-1', 1, 1)`,
		`INSERT INTO seat (id, account_uuid, org_uuid, label, created_at, pick_off) VALUES ('seat_1', 'acct-1', 'org-1', 'work', 1, 1)`,
	)
	s, err := Open(ctx, path, Options{NoBackupBeforeMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v, _ := s.SchemaVersion(ctx); v != LatestVersion() || v < 26 {
		t.Fatalf("version %d", v)
	}
	var prov, label string
	var off int
	if err := s.R().QueryRow(`SELECT provider, label, pick_off FROM seat WHERE id = 'seat_1'`).Scan(&prov, &label, &off); err != nil {
		t.Fatal(err)
	}
	if prov != ProviderClaude || label != "work" || off != 1 {
		t.Fatalf("seat after 0026: %s %s %d", prov, label, off)
	}
	var n int
	if err := s.R().QueryRow(`SELECT count(*) FROM seat WHERE open_url IS NULL AND models_json IS NULL AND reading_json IS NULL AND reading_at IS NULL`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("new seat columns: %v %d", err, n)
	}
	if err := s.R().QueryRow(`SELECT count(*) FROM job_outcome`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("job_outcome: %v %d", err, n)
	}
	if err := s.R().QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'job_outcome_fit'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("job_outcome_fit index: %v %d", err, n)
	}
	if p, reading, err := s.SeatReading(ctx, "seat_1"); err != nil || p != ProviderClaude || reading != nil {
		t.Fatalf("SeatReading: %q %s %v", p, reading, err)
	}
	if _, _, err := s.SeatReading(ctx, "seat_nope"); err != ErrNotFound {
		t.Fatalf("SeatReading of a missing seat: %v", err)
	}
}

func testOutcome(id string, started, updated time.Time, verdict string) jobs.Outcome {
	return jobs.Outcome{Schema: jobs.Schema, RecordID: id, Machine: "m_1", Provider: "grok", Model: "grok-4",
		TaskKind: "fix", Source: jobs.SourceLane, StartedAt: started, UpdatedAt: updated, Verdict: verdict,
		Verdicts: []jobs.VerdictEntry{}}
}

// A resend (same or older updated_at) changes nothing; a newer one replaces the row.
// Prune never removes job_outcome rows, however old.
func TestJobOutcomeUpsertAndPrune(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "hub.db"), Options{NoBackupBeforeMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	upsert := func(o jobs.Outcome) bool {
		t.Helper()
		var changed bool
		if err := s.Write(ctx, func(tx *Tx) error {
			var err error
			changed, err = tx.UpsertJobOutcome(JobOutcomeRow{Outcome: o, Machine: "m_1"})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return changed
	}
	if !upsert(testOutcome("job_00000001", old, old.Add(time.Minute), jobs.Unknown)) {
		t.Fatal("first store: not changed")
	}
	if upsert(testOutcome("job_00000001", old, old.Add(time.Minute), jobs.Unknown)) {
		t.Fatal("resend: changed")
	}
	if upsert(testOutcome("job_00000001", old, old, jobs.Fail)) {
		t.Fatal("older copy: changed")
	}
	if !upsert(testOutcome("job_00000001", old, old.Add(2*time.Minute), jobs.Pass)) {
		t.Fatal("newer copy: not changed")
	}
	got, err := s.JobOutcomes(ctx, JobOutcomeFilter{Since: old.Add(-time.Hour)})
	if err != nil || len(got) != 1 || got[0].Verdict != jobs.Pass || !got[0].UpdatedAt.Equal(old.Add(2*time.Minute)) {
		t.Fatalf("stored: %+v %v", got, err)
	}
	if _, err := s.Prune(ctx, time.Now().Add(time.Hour), false); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.R().QueryRow(`SELECT count(*) FROM job_outcome`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("job_outcome after prune: %v %d", err, n)
	}
}
