package main

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const outsider = "agt_outside"

func (f *fakeExecutor) sessionTitle(_ context.Context, _, session string) string {
	return "Title of " + session
}

func (e *pullEnv) post(session string, args threadPostArgs) (threadPostReply, error) {
	cmd := userCmd(args)
	if session != "" {
		cmd.Caller, cmd.Agent = session, true
	}
	out, err := threadPostCommand(e.a, e.t.Context(), cmd, args)
	if err != nil {
		return threadPostReply{}, err
	}
	return out.(threadPostReply), nil
}

func (e *pullEnv) devRun(b Board) (Card, Agent, string) {
	dev := e.developer("Dev")
	c := e.card(b, "dev", "card", time.Now())
	e.pull()
	run := e.starts(1)[0].Run
	e.started(c.ID)
	return c, dev, run
}

func TestMentionWakesOnlyTheMentionedRole(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	c, devAgent, dev := e.devRun(b)
	qa := e.agent(agentWriteArgs{Name: "Tester", Roles: []string{"QA"}})
	_, err := e.stepDone("agt_"+dev, c.ID, "qa")
	require.NoError(t, err)
	qaRun := e.starts(2)[1].Run
	e.started(c.ID)

	reply, err := e.post("agt_"+dev, threadPostArgs{Card: c.ID, Text: "@QA the login form needs a second look"})
	require.NoError(t, err)

	assert.Equal(t, []Address{agentAddress(qa.ID)}, reply.Woke)
	testutil.Eventually(t, func() bool { return len(e.fx.Delivered()) == 1 }, waitFor)
	d := e.fx.Delivered()[0]
	assert.Equal(t, qaRun, d.Run)
	assert.True(t, d.Wake)
	assert.Contains(t, d.Text, "@QA the login form needs a second look")
	assert.Equal(t, agentAddress(devAgent.ID), reply.Entry.By)
	testutil.Never(t, func() bool { return len(e.fx.Delivered()) > 1 }, quietTime)
}

func TestOnlyAUserPostAsksForAnAnswerInItsLanguage(t *testing.T) {
	const want = "write it in the language of their message"

	assert.Contains(t, wakeText(Card{}, poster{by: userLocal}, "@Developer почему так?"), want)
	assert.NotContains(t, wakeText(Card{}, poster{by: "agent:fa_1"}, "@Developer why?"), want)
}

func TestPlainOrQuietPostWakesNobody(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	c, _, run := e.devRun(b)

	plain, err := e.post("agt_"+run, threadPostArgs{Card: c.ID, Text: "I start with the tests"})
	require.NoError(t, err)
	quiet, err := e.post("", threadPostArgs{Card: c.ID, Text: "@Developer see line 12", Quiet: true})
	require.NoError(t, err)

	assert.Empty(t, plain.Woke)
	assert.Empty(t, quiet.Woke)
	assert.Equal(t, userLocal, quiet.Entry.By)
	_, err = e.post(outsider, threadPostArgs{Card: c.ID, Text: "@Developer hi", Quiet: true})
	require.ErrorIs(t, err, errQuietPost)
	testutil.Never(t, func() bool { return len(e.fx.Delivered()) > 0 }, quietTime)
}

func TestOutsideMentionWakesUpToTheCap(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	_, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, func(b *Board) error {
		b.OutsideWakeCap = 2
		return nil
	})
	require.NoError(t, err)
	c, dev, run := e.devRun(b)

	var replies []threadPostReply
	for range 3 {
		reply, err := e.post(outsider, threadPostArgs{Card: c.ID, Text: "@Developer the build is red"})
		require.NoError(t, err)
		replies = append(replies, reply)
	}

	for _, r := range replies[:2] {
		assert.Equal(t, []Address{agentAddress(dev.ID)}, r.Woke)
		assert.False(t, r.CapReached)
	}
	assert.Empty(t, replies[2].Woke)
	assert.True(t, replies[2].CapReached)
	for _, r := range replies {
		assert.Equal(t, Address("session:"+outsider), r.Entry.By)
		assert.Equal(t, "Title of "+outsider, r.Entry.From)
	}
	testutil.Eventually(t, func() bool { return len(e.fx.Delivered()) == 2 }, waitFor)
	assert.Equal(t, run, e.fx.Delivered()[1].Run)

	e.restart()

	assert.Equal(t, 2, e.cardNow(c.ID).OutsideWakes)
	again, err := e.post(outsider, threadPostArgs{Card: c.ID, Text: "@Developer still red"})
	require.NoError(t, err)
	assert.True(t, again.CapReached)
	testutil.Never(t, func() bool { return len(e.fx.Delivered()) > 2 }, quietTime)
}

func TestOutsideWakeWaitsForAFreeSlot(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	c, dev, run := e.devRun(b)
	until := time.Now().Add(time.Hour)
	e.fx.Set(func(f *fakeExecutor) { f.Caps[runtimeClaude] = CapacityState{LimitUntil: &until} })

	reply, err := e.post(outsider, threadPostArgs{Card: c.ID, Text: "@Developer please rebase"})
	require.NoError(t, err)
	assert.Equal(t, []Address{agentAddress(dev.ID)}, reply.Held)
	assert.Empty(t, reply.Woke)

	e.restart()
	testutil.Never(t, func() bool { return len(e.fx.Delivered()) > 0 }, quietTime)
	e.fx.Set(func(f *fakeExecutor) { delete(f.Caps, runtimeClaude) })
	e.fx.Push(ExecEvent{Kind: execLimitOver, Workspace: testWS, Card: c.ID, Run: run})

	testutil.Eventually(t, func() bool { return len(e.fx.Delivered()) == 1 }, waitFor)
	assert.Equal(t, run, e.fx.Delivered()[0].Run)
	assert.Contains(t, e.fx.Delivered()[0].Text, "please rebase")
	testutil.Never(t, func() bool { return len(e.fx.Delivered()) > 1 }, quietTime)
	assert.Empty(t, e.a.store.wakeList(testWS))
}

func TestWakeOfAFallbackRunFollowsTheLimitOfItsOwnRuntime(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	dev := e.fallbackDev("Dev")
	e.limit(runtimeClaude)
	c := e.card(b, "dev", "card", time.Now())
	e.pull()
	run := e.starts(1)[0].Run
	e.started(c.ID)

	free, err := e.post("", threadPostArgs{Card: c.ID, Text: "@Dev use the other API"})
	require.NoError(t, err)

	assert.Equal(t, []Address{agentAddress(dev.ID)}, free.Woke)
	require.Len(t, e.fx.Delivered(), 1)
	assert.Equal(t, run, e.fx.Delivered()[0].Run)

	e.limit(runtimeCodex)
	e.fx.Set(func(f *fakeExecutor) { delete(f.Caps, runtimeClaude) })

	limited, err := e.post("", threadPostArgs{Card: c.ID, Text: "@Dev and add a test"})
	require.NoError(t, err)

	assert.Equal(t, []Address{agentAddress(dev.ID)}, limited.Held)
}

func TestBoardChangeIsToldToTheCardsAgent(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	c, _, run := e.devRun(b)
	write := boardWriteArgs{Board: b.ID, OutsideWakeCap: new(5)}
	_, err := boardWriteCommand(e.a, t.Context(), userCmd(write), write)
	require.NoError(t, err)

	_, err = boardOnCommand(e.a, t.Context(), userCmd(boardArgs{Board: b.ID}), boardArgs{Board: b.ID})
	require.NoError(t, err)

	testutil.Eventually(t, func() bool { return len(e.fx.Delivered()) == 1 }, waitFor)
	d := e.fx.Delivered()[0]
	assert.Equal(t, run, d.Run)
	assert.Contains(t, d.Text, "Board changed: version 2")
	assert.Contains(t, d.Text, "applies from your next move")
	last := e.a.tl.list(testWS, c.ID, 0, 1)
	require.Len(t, last, 1)
	assert.Equal(t, entryPost, last[0].Kind)
	assert.Equal(t, d.Text, last[0].Text)
}

func TestPostAfterAskResumesTheFallbackTimer(t *testing.T) {
	start := time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC)
	now := start
	a := newTestAppOn(t, newMemKV(), func() time.Time { return now })
	b := a.testBoard(t)
	c, _ := a.waitAtGate(t, b)
	now = start.Add(10 * time.Minute)
	_, err := a.answer(t, c.ID, answerAsk, "", "Why a second service?")
	require.NoError(t, err)

	now = start.Add(30 * time.Minute)
	args := threadPostArgs{Card: c.ID, Text: "It keeps the queue apart from the API."}
	_, err = threadPostCommand(a, t.Context(), agentCmd(args), args)
	require.NoError(t, err)

	reqs := a.store.requestsOf(testWS, c.ID)
	require.Len(t, reqs, 1)
	assert.False(t, reqs[0].Paused)
	require.NotNil(t, reqs[0].Deadline)
	assert.Equal(t, now.Add(50*time.Minute), *reqs[0].Deadline)
}
