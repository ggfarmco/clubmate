package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

type pending struct {
	queued, asked, landing, woken Card
}

func (e *teamEnv) pendingWork(kv *memKV, b Board) pending {
	t := e.t
	kv.mu.Lock()
	key := shareKey(testWS, b.ID)
	share, shared := kv.data[key]
	delete(kv.data, key)
	kv.mu.Unlock()
	a := newTestAppOn(t, kv, e.clk.now)
	a.wire(newFakeExecutor(), e.host)
	defer a.stopWork()
	add := func(step, state, title string) Card {
		c, err := a.store.addCard(t.Context(), testWS, Card{Board: b.ID, Title: title, Step: step, State: state, Requester: userLocal, BroughtBy: userLocal})
		require.NoError(t, err)
		return c
	}
	_, err := agentWriteCommand(a, t.Context(), agentCmd(nil), agentWriteArgs{Name: "Dev", Roles: []string{"Developer"}})
	require.NoError(t, err)
	var p pending
	p.queued = add("dev", stateQueued, "Queued")
	p.asked, _ = a.waitAtGate(t, b)
	p.landing = add("merge", stateQueued, "Landing")
	require.NoError(t, a.rememberRun(t.Context(), testWS, p.landing.ID, pastRun{Run: "fs_land", Step: "dev", Agent: devAgent}))
	p.landing, err = a.store.mutateCard(t.Context(), testWS, p.landing.ID, func(c *Card) error {
		c.Landing = &Landing{Go: true}
		return nil
	})
	require.NoError(t, err)
	p.woken = add("qa", stateBlocked, "Woken")
	require.NoError(t, a.rememberRun(t.Context(), testWS, p.woken.ID, pastRun{Run: "fs_wake", Step: "qa", Agent: devAgent}))
	require.NoError(t, a.store.putWake(t.Context(), testWS, heldWake{ID: "fw_1", Card: p.woken.ID, Run: "fs_wake", Agent: devAgent, Text: "look", At: a.now()}))
	if shared {
		kv.mu.Lock()
		kv.data[key] = share
		kv.mu.Unlock()
	}
	return p
}

func (e *teamEnv) stopped(a *app, board, reason string) {
	e.t.Helper()
	testutil.Eventually(e.t, func() bool {
		sh, _ := a.store.share(testWS, board)
		return sh.StopReason == reason && a.stoppedHere(testWS, board)
	}, waitFor)
}

func TestCrashAtEachWriteLosesAndDoublesNothing(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	first := e.a.testCard(t, b, "qa", stateBlocked)
	e.post(first.ID, "zero")
	e.fast.records = 2
	e.a.stopWork()
	whole := false
	for n := 1; !whole; n++ {
		require.Less(t, n, 200)
		start := e.kv.copy()
		kv := &dyingKV{memKV: start, left: n}
		e.fx = newFakeExecutor()
		e.a = e.open(kv, "mac-1", e.fx)
		err := e.a.shareStart(t.Context(), testWS, b.ID, e.team, nil)
		if err == nil {
			_, err = e.a.tl.append(t.Context(), testWS, first.ID, Entry{Kind: entryPost, By: userLocal, Text: "one"})
		}
		if err == nil {
			_, err = e.a.store.mutateCard(t.Context(), testWS, first.ID, func(c *Card) error { c.Title = "Changed"; return nil })
		}
		testutil.Eventually(t, func() bool {
			sh, _ := e.a.store.share(testWS, b.ID)
			whole = err == nil && sh.Phase == phaseLive && len(sh.Sending) == 0 && e.same(b.ID)
			return kv.died() || whole
		}, waitFor)
		whole = whole && !kv.died()
		e.a.stopWork()

		e.fx = newFakeExecutor()
		e.a = e.open(start, "mac-1", e.fx)
		if _, on := e.a.store.share(testWS, b.ID); !on {
			require.NoError(t, e.a.shareStart(t.Context(), testWS, b.ID, e.team, nil))
		}
		sh := e.live(b.ID)
		require.Empty(t, sh.StopReason, "write %d", n)
		require.Len(t, e.there(b.ID), len(e.here(b.ID)))
		require.NoError(t, e.a.shareReturn(t.Context(), testWS, b.ID))
		testutil.Eventually(t, func() bool { _, on := e.a.store.share(testWS, b.ID); return !on }, waitFor)
		e.a.stopWork()
	}
}

func TestTheOldMacStartsNothingAfterTakeOver(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	e.share(b)
	e.a.stopWork()
	kv := e.kv.copy()
	newFx := newFakeExecutor()
	newMac := e.open(kv, "mac-2", newFx)
	require.NoError(t, newMac.engineTake(t.Context(), testWS, b.ID))
	testutil.Eventually(t, func() bool { state, _ := newMac.engineState(testWS, b.ID); return state == engineRuns }, waitFor)

	e.pendingWork(e.kv, b)
	e.sleep(2 * time.Hour)
	e.reopen("mac-1")
	e.a.tick(t.Context(), testWS)
	e.stopped(e.a, b.ID, stopMoved)
	e.a.tick(t.Context(), testWS)
	e.quiet(e.fx)
	assert.Empty(t, e.a.newsOf(testWS).Entries, "the new Mac tells the news of this board")

	c, err := newMac.store.addCard(t.Context(), testWS, Card{Board: b.ID, Title: "On the new Mac", Step: "qa", State: stateBlocked})
	require.NoError(t, err)
	old := e.a
	e.a = newMac
	e.live(b.ID)
	assert.Contains(t, e.there(b.ID), "card/"+c.ID)
	e.a = old
}
