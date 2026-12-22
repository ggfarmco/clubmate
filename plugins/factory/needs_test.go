package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func (e *pullEnv) askingCard() (Card, string) {
	b := e.board()
	e.developer("Dev")
	c := e.card(b, "dev", "Pick a store", time.Now())
	e.pull()
	run := e.starts(1)[0].Run
	e.started(c.ID)
	e.fx.Set(func(f *fakeExecutor) { f.Links[run] = Link{Session: "agt_" + run} })
	e.fx.Push(ExecEvent{Kind: execAsks, Workspace: testWS, Card: c.ID, Run: run, Request: "req_1", Text: "Which database?"})
	testutil.Eventually(e.t, func() bool {
		needs, _ := e.fx.NeedsOf(testWS)
		return len(needs) == 1
	}, waitFor)
	return c, run
}

func TestAsksEventPutsTheCardInNeedsYou(t *testing.T) {
	e := newPullEnv(t)
	c, run := e.askingCard()

	assert.Equal(t, stateAsksYou, e.cardNow(c.ID).State)
	needs, _ := e.fx.NeedsOf(testWS)
	n := needs[0]
	assert.Equal(t, Need{ID: c.ID, Title: "#1 Pick a store", Label: "Dev", Text: "Which database?", Run: run}, Need{ID: n.ID, Title: n.Title, Label: n.Label, Text: n.Text, Run: n.Run})
	q, ok := openQuestion(e.a.store.requestsOf(testWS, c.ID), run)
	require.True(t, ok)
	assert.Equal(t, "req_1", q.ExecRequest)
	testutil.Eventually(t, func() bool {
		dot, ok := e.host.dot(testWS)
		return ok && dot == 1
	}, waitFor)
}

func TestNeedsEntriesAreSentAgainOnAgentsReady(t *testing.T) {
	e := newPullEnv(t)
	e.askingCard()
	before, sets := e.fx.NeedsOf(testWS)

	e.fx.Push(ExecEvent{Kind: execReady})

	testutil.Eventually(t, func() bool {
		_, n := e.fx.NeedsOf(testWS)
		return n == sets+1
	}, waitFor)
	after, _ := e.fx.NeedsOf(testWS)
	assert.Equal(t, before, after)
}

func TestQuestionOfAnOlderRunOfAQueuedCardIsANeedAndTheCardStaysQueued(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	c := e.card(b, "qa", "Back again", time.Now())
	unlock := e.a.store.lock(testWS)
	require.NoError(t, e.a.store.setPastLocked(t.Context(), testWS, c.ID, pastRun{Run: "fs_old", Step: "dev", Agent: "agent:fa_dev"}))
	unlock()
	e.fx.Set(func(f *fakeExecutor) { f.Links["fs_old"] = Link{Session: "agt_old"} })

	e.fx.Push(ExecEvent{Kind: execAsks, Workspace: testWS, Card: c.ID, Run: "fs_old", Request: "req_1", Text: "Keep the old API?"})

	testutil.Eventually(t, func() bool {
		needs, _ := e.fx.NeedsOf(testWS)
		return len(needs) == 1
	}, waitFor)
	needs, _ := e.fx.NeedsOf(testWS)
	assert.Equal(t, "Keep the old API?", needs[0].Text)
	assert.Equal(t, "fs_old", needs[0].Run)
	assert.Equal(t, stateQueued, e.cardNow(c.ID).State)

	e.fx.Push(ExecEvent{Kind: execAnswered, Workspace: testWS, Card: c.ID, Run: "fs_old"})

	testutil.Eventually(t, func() bool {
		needs, _ := e.fx.NeedsOf(testWS)
		return len(needs) == 0
	}, waitFor)
	assert.Equal(t, stateQueued, e.cardNow(c.ID).State)
}

func TestGivenBackGateOfAMovedOnCardIsANeed(t *testing.T) {
	e, clk := newClockEnv(t)
	c, r := e.a.waitAtGate(t, e.a.testBoard(t))
	clk.advance(61 * time.Minute)
	e.tick()
	run := e.starts(1)[0].Run
	_, err := e.verdict(run, r.ID, verdictApprove, "", "the design keeps one store")
	require.NoError(t, err)
	_, err = giveBackCommand(e.a, t.Context(), userCmd(cardArgs{Card: c.ID}), cardArgs{Card: c.ID})
	require.NoError(t, err)

	needs := e.a.needList(testWS)

	require.Len(t, needs, 1)
	assert.Equal(t, onTheMac+"the Architect gate is given back to you", needs[0].Text)
	assert.Equal(t, "dev", e.cardNow(c.ID).Step)
}

func TestQuestionThatWentAwayDuringARestartLeavesNeedsYou(t *testing.T) {
	e := newPullEnv(t)
	c, run := e.askingCard()
	e.restart()
	require.Len(t, e.a.needList(testWS), 1)

	e.fx.Push(ExecEvent{Kind: execQuiet, Workspace: testWS, Card: c.ID, Run: run})

	testutil.Eventually(t, func() bool {
		needs, _ := e.fx.NeedsOf(testWS)
		return len(needs) == 0 && e.cardNow(c.ID).State == stateWorking
	}, waitFor)
}

func TestQuietSessionLeavesACardTakenByHandInNeedsYou(t *testing.T) {
	e := newPullEnv(t)
	c := e.card(e.board(), "dev", "By hand", time.Now())
	_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error {
		c.State, c.Ask = stateAsksYou, askByHand
		return nil
	})
	require.NoError(t, err)

	assert.False(t, e.a.quiet(t.Context(), ExecEvent{Kind: execQuiet, Workspace: testWS, Card: c.ID, Run: "fs_old"}))

	assert.Equal(t, stateAsksYou, e.cardNow(c.ID).State)
}
