package main

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func (e *pullEnv) planBoard() Board {
	b := e.board()
	b, err := e.a.store.mutateBoard(e.t.Context(), testWS, b.ID, func(b *Board) error {
		b.Steps = append([]Step{{ID: "plan", Title: "Plan", Role: "developer", Column: columnProgress}}, b.Steps...)
		b.Steps[slices.IndexFunc(b.Steps, func(s Step) bool { return s.ID == "dev" })].SameAgentAs = "plan"
		b.Moves = append(b.Moves, Move{From: "plan", To: "dev"})
		return checkBoard(*b)
	})
	require.NoError(e.t, err)
	return b
}

func (e *pullEnv) didPlan(card string, by Address, ended bool) {
	require.NoError(e.t, e.a.rememberRun(e.t.Context(), testWS, card, pastRun{Run: "fs_plan_" + card, Step: "plan", Agent: by, Ended: ended}))
}

func TestStepWaitsForTheAgentThatDidTheNamedStep(t *testing.T) {
	e := newPullEnv(t)
	b := e.planBoard()
	zed := e.developer("Zed")
	amy := e.developer("Amy")
	busy := e.card(b, "dev", "busy", time.Now().Add(-time.Hour))
	e.didPlan(busy.ID, zed.address(), true)
	e.pull()
	run := e.starts(1)[0].Run
	assert.Equal(t, zed.address(), e.started(busy.ID).Agent)
	c := e.card(b, "dev", "planned by Zed", time.Now())
	e.didPlan(c.ID, zed.address(), true)

	e.pull()

	testutil.Eventually(t, func() bool { return e.cardNow(c.ID).Waits == "waits for Zed, who did Plan" }, waitFor)
	line, _ := e.a.stateLine(b, e.cardNow(c.ID))
	assert.Equal(t, "Developer · queued · waits for Zed, who did Plan", line)
	testutil.Never(t, func() bool { return len(e.fx.Started()) > 1 }, quietTime)

	_, err := e.stepDone("agt_"+run, busy.ID, "qa")
	require.NoError(t, err)

	assert.Equal(t, c.ID, e.starts(2)[1].Card)
	assert.Equal(t, zed.address(), e.started(c.ID).Agent)
	assert.Empty(t, e.cardNow(c.ID).Waits)
	assert.NotEqual(t, amy.address(), e.started(c.ID).Agent)
}

func TestStepOfAGoneAgentGoesToAnotherAndAnOpenRunOfTheStepComesFirst(t *testing.T) {
	e := newPullEnv(t)
	b := e.planBoard()
	zed := e.developer("Zed")
	amy := e.developer("Amy")
	back := e.card(b, "dev", "comes back", time.Now().Add(-time.Hour))
	e.didPlan(back.ID, zed.address(), true)
	require.NoError(t, e.a.rememberRun(t.Context(), testWS, back.ID, pastRun{Run: "fs_amy_dev", Step: "dev", Agent: amy.address()}))
	gone := e.card(b, "dev", "planned by a deleted agent", time.Now())
	e.didPlan(gone.ID, agentAddress("fa_gone"), true)

	e.pull()

	testutil.Eventually(t, func() bool { return len(e.fx.Delivered()) == 1 }, waitFor)
	assert.Equal(t, "fs_amy_dev", e.fx.Delivered()[0].Run)
	assert.Equal(t, amy.address(), e.started(back.ID).Agent)
	assert.Equal(t, gone.ID, e.starts(1)[0].Card)
	assert.Equal(t, zed.address(), e.started(gone.ID).Agent)
	assert.Empty(t, e.cardNow(gone.ID).Waits)
}

func TestBusyAgentOfTheOpenRunPassesTheCardToTheOneThatDidTheNamedStep(t *testing.T) {
	e := newPullEnv(t)
	b := e.planBoard()
	zed := e.developer("Zed")
	amy := e.developer("Amy")
	now := time.Now()
	busy := e.card(b, "dev", "busy", now.Add(-2*time.Hour))
	e.didPlan(busy.ID, amy.address(), true)
	e.pull()
	assert.Equal(t, amy.address(), e.started(busy.ID).Agent)
	back := func(title string, since time.Time) Card {
		c := e.card(b, "dev", title, since)
		e.didPlan(c.ID, zed.address(), true)
		require.NoError(t, e.a.rememberRun(t.Context(), testWS, c.ID, pastRun{Run: "fs_amy_" + c.ID, Step: "dev", Agent: amy.address()}))
		return c
	}
	first := back("Amy is busy, Zed is free", now.Add(-time.Hour))
	second := back("both are busy", now)
	e.developer("Bob")

	e.pull()

	assert.Equal(t, zed.address(), e.started(first.ID).Agent)
	testutil.Eventually(t, func() bool { return e.cardNow(second.ID).Waits == "waits for Zed, who did Plan" }, waitFor)
	testutil.Never(t, func() bool { return len(e.fx.Started()) > 2 }, quietTime)
}

func TestBoardRefusesABadSameAgentAs(t *testing.T) {
	for name, same := range map[string]string{"itself": "dev", "missing": "nope", "another role": "qa"} {
		b := developmentBoard()
		b.Steps[slices.IndexFunc(b.Steps, func(s Step) bool { return s.ID == "dev" })].SameAgentAs = same
		assert.ErrorContains(t, checkBoard(b), "sameAgentAs", name)
	}
}
