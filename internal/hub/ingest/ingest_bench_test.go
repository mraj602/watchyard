package ingest_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/record"
)

// One batch of 50 new token rows, on a hub that already has 100,000.
func BenchmarkIngestTokenRows(b *testing.B) {
	f := newFixture(b)
	m := "m_" + record.NewID(t0)
	d := f.device("laptop", m)
	start := f.clock().Add(-24 * time.Hour)
	n := 0
	batch := func() *record.Record {
		at := start.Add(time.Duration(n) * 2 * time.Second)
		rows := make([]record.TokenRow, 50)
		for i := range rows {
			rows[i] = row(fmt.Sprintf("k%d-%d", n, i), fmt.Sprintf("s%d", i%5), at.Add(time.Duration(i)*time.Millisecond), "/p")
			rows[i].Model, rows[i].Input, rows[i].Output = "claude-x", 10, 20
		}
		n++
		return tokenRows(b, m, at, rows)
	}
	for range 2000 {
		f.ingest(d, batch())
	}
	for b.Loop() {
		r := batch()
		f.ingest(d, r)
	}
}
