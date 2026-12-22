package api

import (
	"context"
	"sync"
	"time"

	"github.com/mraj602/watchyard/internal/hub/store"
)

// How long a shared analytics scan is reused, and how many scans are remembered.
// Analytics is not real-time: the TTL is the invalidation. Oldest entries are dropped.
const (
	anaScanTTL     = 60 * time.Second
	anaScanEntries = 8
)

const (
	anaBuckets  = "buckets"
	anaSessions = "sessions"
)

// anaScanKey is one TokenBuckets or TokenSessions scan. daily and heatmap share a
// buckets scan; models, projects and sessions share a sessions scan. The key is the
// filter those reports pass through unchanged.
type anaScanKey struct {
	kind string
	from int64
	to   int64
	seat string
}

type anaScanEntry struct {
	key anaScanKey
	at  time.Time
	val any
}

// anaFlight is one scan currently running. Concurrent callers of the same key wait on
// done and share val.
type anaFlight struct {
	done chan struct{}
	val  any
	err  error
}

// anaScanCache is the server's memory of recent analytics scans.
type anaScanCache struct {
	now     func() time.Time
	ttl     time.Duration
	max     int
	mu      sync.Mutex
	items   []anaScanEntry // oldest first
	flights map[anaScanKey]*anaFlight
	waiters int // callers blocked on an in-flight scan
}

func newAnaScanCache(now func() time.Time) *anaScanCache {
	return &anaScanCache{
		now:     now,
		ttl:     anaScanTTL,
		max:     anaScanEntries,
		flights: map[anaScanKey]*anaFlight{},
	}
}

// do returns the cached scan, or runs load once while other callers of key wait for it.
// A failed load is shared with the waiters and not remembered.
func (c *anaScanCache) do(ctx context.Context, key anaScanKey, load func(context.Context) (any, error)) (any, error) {
	c.mu.Lock()
	if v, ok := c.lookup(key); ok {
		c.mu.Unlock()
		return v, nil
	}
	if f := c.flights[key]; f != nil {
		c.mu.Unlock()
		return c.wait(ctx, f)
	}
	f := &anaFlight{done: make(chan struct{})}
	c.flights[key] = f
	c.mu.Unlock()

	val, err := load(ctx)

	c.mu.Lock()
	if err == nil {
		c.put(key, val)
	}
	delete(c.flights, key)
	f.val, f.err = val, err
	close(f.done)
	c.mu.Unlock()
	return val, err
}

// lookup returns a fresh value. The caller holds c.mu.
func (c *anaScanCache) lookup(key anaScanKey) (any, bool) {
	now := c.now()
	for i := range c.items {
		e := &c.items[i]
		if e.key != key {
			continue
		}
		if now.Sub(e.at) >= c.ttl {
			return nil, false
		}
		return e.val, true
	}
	return nil, false
}

// put stores val and drops expired entries, then the oldest, so at most c.max remain.
// The caller holds c.mu.
func (c *anaScanCache) put(key anaScanKey, val any) {
	now := c.now()
	kept := make([]anaScanEntry, 0, len(c.items))
	for _, e := range c.items {
		if e.key == key || now.Sub(e.at) >= c.ttl {
			continue
		}
		kept = append(kept, e)
	}
	if extra := len(kept) - (c.max - 1); extra > 0 {
		kept = kept[extra:]
	}
	c.items = append(kept, anaScanEntry{key: key, at: now, val: val})
}

func (c *anaScanCache) wait(ctx context.Context, f *anaFlight) (any, error) {
	c.mu.Lock()
	c.waiters++
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.waiters--
		c.mu.Unlock()
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-f.done:
		return f.val, f.err
	}
}

func (s *Server) tokenBuckets(ctx context.Context, f store.AnalyticsFilter) ([]store.TokenBucket, error) {
	v, err := s.anaScans.do(ctx, anaScanKey{kind: anaBuckets, from: f.FromMS, to: f.ToMS, seat: f.Seat}, func(ctx context.Context) (any, error) {
		return s.store.TokenBuckets(ctx, f)
	})
	if err != nil {
		return nil, err
	}
	return v.([]store.TokenBucket), nil
}

func (s *Server) tokenSessions(ctx context.Context, f store.AnalyticsFilter) ([]store.TokenSession, error) {
	v, err := s.anaScans.do(ctx, anaScanKey{kind: anaSessions, from: f.FromMS, to: f.ToMS, seat: f.Seat}, func(ctx context.Context) (any, error) {
		return s.store.TokenSessions(ctx, f)
	})
	if err != nil {
		return nil, err
	}
	return v.([]store.TokenSession), nil
}
