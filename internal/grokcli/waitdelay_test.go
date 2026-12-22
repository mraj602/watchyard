package grokcli

import (
	"context"
	"testing"
	"time"
)

// A grandchild that keeps the stdout pipe open must not hold UsageOf past WaitDelay.
func TestUsageOfBoundedByWaitDelay(t *testing.T) {
	bin := fake(t, `sleep 30 &
sleep 30`)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	UsageOf(ctx, bin, nil, "a1")
	if d := time.Since(start); d > 6*time.Second {
		t.Fatalf("UsageOf blocked %v", d)
	}
}
