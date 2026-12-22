package api

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Two overlapping calls of one key run the scan once and share it. A later call within
// the TTL does not run it again. Once the TTL has passed, the next call runs it again.
func TestAnaScanCacheSharesOneCallUntilTTL(t *testing.T) {
	clk := &anaClock{t: time.Unix(1_700_000_000, 0)}
	c := newAnaScanCache(clk.now)
	key := anaScanKey{kind: anaBuckets, from: 1, to: 2, seat: "seat_a"}

	var calls atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	load := func(context.Context) (any, error) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		return "row", nil
	}

	var wg sync.WaitGroup
	var a, b any
	var aerr, berr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		a, aerr = c.do(context.Background(), key, load)
	}()
	<-entered
	wg.Add(1)
	go func() {
		defer wg.Done()
		b, berr = c.do(context.Background(), key, load)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		c.mu.Lock()
		n := c.waiters
		c.mu.Unlock()
		if n >= 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("second call did not join the in-flight scan")
		}
		time.Sleep(time.Millisecond)
	}
	close(release)
	wg.Wait()
	if aerr != nil || berr != nil || a != "row" || b != "row" {
		t.Fatalf("results %v %v errs %v %v", a, b, aerr, berr)
	}
	if calls.Load() != 1 {
		t.Fatalf("store calls while shared: %d", calls.Load())
	}

	if v, err := c.do(context.Background(), key, load); err != nil || v != "row" || calls.Load() != 1 {
		t.Fatalf("within TTL: %v %v calls %d", v, err, calls.Load())
	}

	clk.advance(anaScanTTL)
	if v, err := c.do(context.Background(), key, load); err != nil || v != "row" || calls.Load() != 2 {
		t.Fatalf("after TTL: %v %v calls %d", v, err, calls.Load())
	}
}

// Remembering a handful of scans drops the oldest so the cache cannot grow without bound.
func TestAnaScanCacheDropsOldest(t *testing.T) {
	clk := &anaClock{t: time.Unix(1_700_000_000, 0)}
	c := newAnaScanCache(clk.now)
	var calls atomic.Int32
	load := func(context.Context) (any, error) {
		calls.Add(1)
		return "v", nil
	}
	for i := 0; i < anaScanEntries+1; i++ {
		if _, err := c.do(context.Background(), anaScanKey{kind: anaBuckets, from: int64(i)}, load); err != nil {
			t.Fatal(err)
		}
	}
	before := calls.Load()
	if _, err := c.do(context.Background(), anaScanKey{kind: anaBuckets, from: 1}, load); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != before {
		t.Fatalf("newer entry was dropped, calls %d", calls.Load())
	}
	if _, err := c.do(context.Background(), anaScanKey{kind: anaBuckets, from: 0}, load); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != before+1 {
		t.Fatalf("oldest entry still cached, calls %d", calls.Load())
	}
}

type anaClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *anaClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *anaClock) advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}
