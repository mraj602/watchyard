package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Recent samples of a seat are found by time, not by reading all the seat ever had.
func TestRecentSamplesUseTimeIndex(t *testing.T) {
	ctx := context.Background()
	s, err := openSeeded(ctx, filepath.Join(t.TempDir(), "hub.db"), Options{NoBackupBeforeMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rows, err := s.r.Query(`EXPLAIN QUERY PLAN SELECT ts FROM limit_sample WHERE `+s.sampleSeat(s.now().Add(-time.Hour))+
		` = ? AND ts >= ? ORDER BY ts DESC LIMIT 9`, "seat", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var a, b, c int
		var d string
		if err := rows.Scan(&a, &b, &c, &d); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, d)
	}
	if got := strings.Join(plan, "; "); !strings.Contains(got, "limit_sample_ts") || strings.Contains(got, "TEMP B-TREE") {
		t.Fatalf("plan: %s", got)
	}
	if got := s.sampleSeat(s.now().Add(-30 * 24 * time.Hour)); got != "seat_id" {
		t.Fatalf("a long range: %s", got)
	}
}
