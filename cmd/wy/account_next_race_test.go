package main

import (
	"strings"
	"sync"
	"testing"
)

// The read of the ledger, the pick and the lease are one locked step: callers at the same
// moment see each other's leases, so they split between the accounts as callers one after
// another would, the burst cap (6) included.
func TestAccountNextConcurrentLeases(t *testing.T) {
	f := newNextFixture(t)
	if r := f.run("--no-hub", "--no-reserve"); r.code != 0 {
		t.Fatalf("%+v", r)
	}
	const n = 12
	got := make([]nextRun, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i] = f.run("--no-hub")
		}()
	}
	wg.Wait()
	count := map[string]int{}
	for _, r := range got {
		if r.code != 0 {
			t.Fatalf("%+v", r)
		}
		count[strings.Fields(r.out)[0]]++
	}
	if count["claude"] != n/2 || count["claude-2"] != n/2 {
		t.Fatalf("leases per account %v, want %d each", count, n/2)
	}
}
