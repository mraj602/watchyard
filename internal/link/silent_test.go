package link

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestSilent(t *testing.T) {
	const wait = 100 * time.Millisecond
	hang := func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	unsent := func(context.Context) error { return errors.New("failed to acquire lock") }
	for _, c := range []struct {
		name  string
		pings []func(context.Context) error // the last one repeats
		busy  int64
		want  bool
	}{
		{"answers", []func(context.Context) error{func(context.Context) error { return nil }}, 0, false},
		{"slow once", []func(context.Context) error{hang, func(context.Context) error { return nil }}, 0, false},
		{"behind a long write", []func(context.Context) error{unsent, unsent, func(context.Context) error { return nil }}, 0, false},
		{"gone", []func(context.Context) error{hang}, 0, true},
		{"never sent", []func(context.Context) error{unsent}, 0, true},
		{"busy here", []func(context.Context) error{hang}, 1, false},
	} {
		var busy atomic.Int64
		busy.Store(c.busy)
		n := 0
		got := Silent(context.Background(), func(ctx context.Context) error {
			p := c.pings[min(n, len(c.pings)-1)]
			n++
			return p(ctx)
		}, wait, &busy)
		if got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}
