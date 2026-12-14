package main

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"clubmate/internal/testutil"
	"clubmate/plugins/internal/agentsapi"
)

func TestFailedTurnPublishIsRetriedAndStaysOwedUntilSent(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	publishes := 0
	h := scriptedHost(t, func(method, _ string) any {
		if method != "bus.publish" {
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		publishes++
		if publishes == 1 {
			return 42
		}
		return nil
	})
	n := newNotifier(h, t.TempDir())
	n.back = time.Millisecond
	s := newSession(record{ID: "agt_1", Workspace: "ws"}, nil, false, func(string, bool) {})
	first, second := agentsapi.Turn{Workspace: "ws", Session: "agt_1", Turn: 1, Status: statusDone}, agentsapi.Turn{Workspace: "ws", Session: "agt_1", Turn: 2, Status: statusError}

	n.turn(s, first)
	n.turn(s, second)

	testutil.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		s.mu.RLock()
		defer s.mu.RUnlock()
		return publishes == 3 && len(s.turnsOwed) == 0
	}, 10*time.Second)
}

func TestHeldTurnsWaitForTheEarliestRetryNotForAFollowerWithNoDueTime(t *testing.T) {
	t.Parallel()
	retry := time.Now().Add(time.Second)
	held := []turnOut{{t: agentsapi.Turn{Session: "agt_1", Turn: 1}, due: retry}, {t: agentsapi.Turn{Session: "agt_1", Turn: 2}}}

	assert.Equal(t, retry, nextDue(held))
}
