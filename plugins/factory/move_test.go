package main

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func (e *pullEnv) limitedRun(back time.Duration) (Card, string) {
	b := e.board()
	e.fallbackDev("Dev")
	c := e.card(b, "dev", "card", time.Now())
	e.pull()
	run := e.starts(1)[0].Run
	e.started(c.ID)
	until := time.Now().Add(back)
	e.fx.Set(func(f *fakeExecutor) { f.Caps[runtimeClaude] = CapacityState{LimitUntil: &until} })
	e.fx.Push(ExecEvent{Kind: execLimit, Workspace: testWS, Card: c.ID, Run: run, Until: &until})
	return c, run
}

func TestLimitedStepMovesToTheFallbackAndTheOldRunsEndChangesNothing(t *testing.T) {
	e := newPullEnv(t)
	c, old := e.limitedRun(2 * time.Hour)

	s := e.starts(2)[1]
	assert.Equal(t, []string{old}, e.fx.Stopped())
	assert.NotEqual(t, old, s.Run)
	assert.Equal(t, []string{runtimeCodex, "gpt-5.5"}, []string{s.Runtime, s.Model})
	assert.Contains(t, s.Prompt, movedLine)
	cl := e.started(c.ID)
	assert.Equal(t, []any{s.Run, 1, false}, []any{cl.Run, cl.Tries, cl.Moving})
	assert.Equal(t, stateWorking, e.cardNow(c.ID).State)
	assert.Contains(t, e.marks(c.ID)[0], "moved to Gpt-5.5 (model): claude is limited until ")

	e.fx.Push(ExecEvent{Kind: execEnded, Workspace: testWS, Card: c.ID, Run: old})

	testutil.Never(t, func() bool { return len(e.fx.Started()) > 2 }, quietTime)
	assert.Equal(t, s.Run, e.started(c.ID).Run)
}

func TestShortLimitKeepsTheStepOnItsRun(t *testing.T) {
	e := newPullEnv(t)
	c, _ := e.limitedRun(5 * time.Minute)

	testutil.Eventually(t, func() bool { return e.cardNow(c.ID).State == stateWaitsForLimit }, waitFor)
	e.pull()
	testutil.Never(t, func() bool { return len(e.fx.Stopped()) > 0 || len(e.fx.Started()) > 1 }, quietTime)
}

func TestMoveWhoseStopFailedFinishesAfterARestart(t *testing.T) {
	e := newPullEnv(t)
	e.fx.Set(func(f *fakeExecutor) { f.StopErr = errors.New("timed out") })
	c, old := e.limitedRun(2 * time.Hour)
	testutil.Eventually(t, func() bool { return len(e.fx.Stopped()) > 0 }, waitFor)
	cl, _ := e.a.store.claim(testWS, c.ID)
	require.Equal(t, []any{old, true, runtimeCodex}, []any{cl.Run, cl.Moving, cl.MoveRuntime})

	e.fx.Set(func(f *fakeExecutor) {
		f.StopErr = nil
		f.Caps = map[string]CapacityState{}
	})
	e.restart()

	s := e.starts(2)[1]
	assert.Equal(t, runtimeCodex, s.Runtime)
	assert.Equal(t, s.Run, e.started(c.ID).Run)
}

func TestOldRunEndingOrFailingBeforeTheSwapFinishesTheMove(t *testing.T) {
	for _, kind := range []string{execEnded, execFailed} {
		t.Run(kind, func(t *testing.T) {
			e := newPullEnv(t)
			e.fx.Set(func(f *fakeExecutor) { f.StopErr = errors.New("timed out") })
			c, old := e.limitedRun(2 * time.Hour)
			testutil.Eventually(t, func() bool {
				cl, _ := e.a.store.claim(testWS, c.ID)
				return cl.Moving
			}, waitFor)

			e.fx.Push(ExecEvent{Kind: kind, Workspace: testWS, Card: c.ID, Run: old, Text: "closed"})

			s := e.starts(2)[1]
			assert.Equal(t, runtimeCodex, s.Runtime)
			assert.Equal(t, []any{s.Run, 1}, []any{e.started(c.ID).Run, e.started(c.ID).Tries})
			assert.Equal(t, stateWorking, e.cardNow(c.ID).State)
		})
	}
}
