package main

import (
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/agent"
	"github.com/mraj602/watchyard/internal/peerlink"
)

// peers.md 4.3: the slowest send still answers its caller. A caller that loses the answer
// takes the send for failed and sends again under a new id.
func TestSlowestSendStillAnswers(t *testing.T) {
	const frame = 5 * time.Second // peerlink's bound on writing one frame
	slowest := 2*(frame+peerlink.ListWait) + 3*frame + 2*peerlink.RetryWait + frame + peerlink.AckWait
	if slowest > agent.SendTime {
		t.Errorf("a send may take %v before its wait, the caller allows %v", slowest, agent.SendTime)
	}
	if agent.ConnTime <= agent.SendTime+agent.MaxWait {
		t.Errorf("the agent hangs up after %v, a caller waits up to %v", agent.ConnTime, agent.SendTime+agent.MaxWait)
	}
}
