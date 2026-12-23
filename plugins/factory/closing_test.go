package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const closeReason = "Card #13 already has the shared board."

func (e *pullEnv) suggested() (Card, Request, string) {
	b := e.board()
	dev := agentWriteArgs{Name: "Dev", Roles: []string{"Developer"}, Fallbacks: &[]string{"question=model:claude/opus"}}
	_, err := agentWriteCommand(e.a, e.t.Context(), userCmd(dev), dev)
	require.NoError(e.t, err)
	c := e.card(b, "dev", "Share a board", e.a.now())
	require.NoError(e.t, e.a.pullOnce(e.t.Context(), testWS))
	run := e.starts(1)[0].Run
	testutil.Eventually(e.t, func() bool {
		cl, _ := e.a.store.claim(testWS, c.ID)
		return cl.Started
	}, waitFor)
	args := stepDoneArgs{Card: c.ID, Close: closeReason, Notes: "I compared both cards."}
	cmd := agentCmd(args)
	cmd.Caller = "agt_" + run
	_, err = stepDoneCommand(e.a, e.t.Context(), cmd, args)
	require.NoError(e.t, err)
	r, ok := e.a.closingOf(testWS, c.ID)
	require.True(e.t, ok)
	c, _ = e.a.store.card(testWS, c.ID)
	return c, r, run
}

func TestASuggestionToCloseStartsNothingUntilTheUserAnswersAlsoAfterARestart(t *testing.T) {
	e, clk := newClockEnv(t)
	c, r, run := e.suggested()
	require.NoError(t, e.a.asks(t.Context(), ExecEvent{Kind: execAsks, Workspace: testWS, Card: c.ID, Run: run, Request: "rq_1", Text: "Which provider?"}))
	hour := func() {
		for range 60 {
			clk.advance(time.Minute)
			_, err := e.a.dueRequestsBy(t.Context(), testWS, clk.now(), true, func(Address) bool { return false }, nil)
			require.NoError(t, err)
			e.a.tick(t.Context(), testWS)
		}
		testutil.Never(t, func() bool { return len(e.fx.Started())+len(e.fx.Delivered()) > 1 }, quietTime)
	}
	hour()
	require.NoError(t, e.a.answered(t.Context(), ExecEvent{Workspace: testWS, Card: c.ID, Run: run}))

	e.a.stopWork()
	e.a = newTestAppOn(t, e.kv, clk.now)
	e.a.wire(e.fx, e.host)
	t.Cleanup(e.a.stopWork)
	e.a.startLoop()
	hour()

	needs := e.a.needList(testWS)
	require.Len(t, needs, 1)
	assert.Equal(t, closeReason, needs[0].Text)

	keep := closeAnswerArgs{Card: c.ID, Request: r.ID, Answer: verdictKeep, Note: "Do the phone part."}
	for range 2 {
		_, err := closeAnswerCommand(e.a, t.Context(), userCmd(keep), keep)
		require.NoError(t, err)
	}
	testutil.Eventually(t, func() bool { return len(e.fx.Started())+len(e.fx.Delivered()) == 2 }, waitFor)
	testutil.Never(t, func() bool { return len(e.fx.Started())+len(e.fx.Delivered()) > 2 }, quietTime)
}

func TestOnlyTheUserAnswersASuggestionToClose(t *testing.T) {
	e := newPullEnv(t)
	c, r, run := e.suggested()

	for _, answer := range []string{verdictClose, verdictKeep} {
		args := closeAnswerArgs{Card: c.ID, Request: r.ID, Answer: answer}
		_, err := closeAnswerCommand(e.a, t.Context(), agentCmd(args), args)
		require.ErrorIs(t, err, errUserOnlyClosing)
	}
	verdict := verdictArgs{Request: r.ID, Verdict: verdictApprove, Notes: "yes"}
	cmd := agentCmd(verdict)
	cmd.Caller = "agt_" + run
	_, err := verdictCommand(e.a, t.Context(), cmd, verdict)
	require.ErrorIs(t, err, errCloseRequest)

	now, _ := e.a.store.card(testWS, c.ID)
	assert.Equal(t, c, now)
}
