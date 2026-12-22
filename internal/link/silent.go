package link

import (
	"context"
	"sync/atomic"
	"time"
)

// Silent pings the other side of a WebSocket and says whether it is gone: no pong within
// wait, nor to the pings after that, for 2 × wait in all. One missed pong proves nothing: a
// live side that is handling a message is not reading, and a ping waits behind a long message
// being written (the library gives it 5 s). busy is odd while this side handles a message,
// and moves with each one: it reads nothing then, so a pong missed is its own doing.
func Silent(ctx context.Context, ping func(context.Context) error, wait time.Duration, busy *atomic.Int64) bool {
	for start := time.Now(); ; {
		before := busy.Load()
		pctx, cancel := context.WithTimeout(ctx, wait)
		err := ping(pctx)
		cancel()
		if err == nil || ctx.Err() != nil || before%2 == 1 || busy.Load() != before {
			return false
		}
		if time.Since(start) >= 2*wait {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(min(wait/10, time.Second)):
		}
	}
}
