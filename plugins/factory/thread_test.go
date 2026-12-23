package main

import (
	"context"
	"errors"
	"sync"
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

func (e *pullEnv) challenge(b Board, title string) (Card, string, string) {
	c := e.card(b, "dev", title, time.Now())
	n := len(e.fx.Started())
	e.pull()
	author := e.starts(n + 1)[n].Run
	e.started(c.ID)
	_, err := e.stepDone("agt_"+author, c.ID, "qa")
	require.NoError(e.t, err)
	challenger := e.starts(n + 2)[n+1].Run
	e.started(c.ID)
	return c, author, challenger
}

func (e *pullEnv) closeSession(card, run string) {
	e.fx.Push(ExecEvent{Kind: execEnded, Workspace: testWS, Card: card, Run: run})
	testutil.Eventually(e.t, func() bool { return !e.a.runOpen(testWS, card, run) }, waitFor)
}

func (e *pullEnv) deliveredTo(run string) []string {
	var out []string
	for _, d := range e.fx.Delivered() {
		if d.Run == run {
			out = append(out, d.Text)
		}
	}
	return out
}

func TestMentionReopensTheClosedSessionOfTheAuthor(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	dev := e.developer("Dev")
	e.agent(agentWriteArgs{Name: "Tester", Roles: []string{"QA"}})
	c, author, challenger := e.challenge(b, "card")
	e.closeSession(c.ID, author)

	reply, err := e.post("agt_"+challenger, threadPostArgs{Card: c.ID, Text: "@Developer why a second table?"})
	require.NoError(t, err)

	assert.Equal(t, []Address{agentAddress(dev.ID)}, reply.Woke)
	assert.Empty(t, reply.Queued)
	assert.Equal(t, []string{author}, e.fx.Reopened())
	require.Len(t, e.deliveredTo(author), 1)
	assert.Contains(t, e.deliveredTo(author)[0], "why a second table?")
	assert.True(t, e.a.runOpen(testWS, c.ID, author))
	assert.Equal(t, "qa", e.cardNow(c.ID).Step)
}

func TestBusyAuthorAnswersOneMentionAtATime(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	dev := e.developer("Dev")
	e.agent(agentWriteArgs{Name: "Tester", Roles: []string{"QA"}, CardsAtOnce: new(2)})
	one, authorOne, challengerOne := e.challenge(b, "one")
	two, authorTwo, challengerTwo := e.challenge(b, "two")
	busy := e.card(b, "dev", "busy", time.Now())
	e.pull()
	e.started(busy.ID)
	e.closeSession(two.ID, authorTwo)

	first, err := e.post("agt_"+challengerOne, threadPostArgs{Card: one.ID, Text: "@Developer first?"})
	require.NoError(t, err)
	second, err := e.post("agt_"+challengerTwo, threadPostArgs{Card: two.ID, Text: "@Developer second?"})
	require.NoError(t, err)

	assert.Equal(t, []Address{agentAddress(dev.ID)}, first.Woke)
	assert.Equal(t, []Address{agentAddress(dev.ID)}, second.Held)
	e.restart()
	e.a.poke(testWS)
	testutil.Never(t, func() bool { return len(e.deliveredTo(authorTwo)) > 0 }, quietTime)

	_, err = e.post("agt_"+authorOne, threadPostArgs{Card: one.ID, Text: "Because of the API."})
	require.NoError(t, err)
	e.a.poke(testWS)

	testutil.Eventually(t, func() bool { return len(e.deliveredTo(authorTwo)) == 1 }, waitFor)
	assert.Equal(t, []string{authorTwo}, e.fx.Reopened())
}

func TestPosterLearnsThatNobodyWillAnswer(t *testing.T) {
	tests := []struct {
		name string
		lose func(e *pullEnv, card, author string)
	}{
		{name: "the session closes before it posts", lose: func(e *pullEnv, card, author string) {
			e.closeSession(card, author)
		}},
		{name: "the session fails", lose: func(e *pullEnv, card, author string) {
			e.fx.Push(ExecEvent{Kind: execFailed, Workspace: testWS, Card: card, Run: author, Text: "no such session"})
		}},
		{name: "the author stays silent", lose: func(e *pullEnv, _, _ string) {
			sent := e.a.store.wakeList(testWS)
			require.Len(e.t, sent, 1)
			sent[0].Sent = new(sent[0].Sent.Add(-answerTime))
			require.NoError(e.t, e.a.store.putWake(e.t.Context(), testWS, sent[0]))
			e.restart()
			e.a.poke(testWS)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newPullEnv(t)
			b := e.board()
			e.developer("Dev")
			e.agent(agentWriteArgs{Name: "Tester", Roles: []string{"QA"}})
			c, author, challenger := e.challenge(b, "card")
			_, err := e.post("agt_"+challenger, threadPostArgs{Card: c.ID, Text: "@Developer why?"})
			require.NoError(t, err)

			tt.lose(e, c.ID, author)

			testutil.Eventually(t, func() bool { return len(e.deliveredTo(challenger)) == 1 }, waitFor)
			assert.Contains(t, e.deliveredTo(challenger)[0], "Dev did not answer the mention")
			testutil.Eventually(t, func() bool { return len(e.a.store.wakeList(testWS)) == 0 }, waitFor)
			assert.Equal(t, stateWorking, e.cardNow(c.ID).State)
		})
	}
}

func TestSessionThatCannotReopenIsTriedAgainThenReported(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	dev := e.developer("Dev")
	e.agent(agentWriteArgs{Name: "Tester", Roles: []string{"QA"}})
	c, author, challenger := e.challenge(b, "card")
	e.closeSession(c.ID, author)
	e.fx.Set(func(f *fakeExecutor) { f.OpenErr = errors.New("its worktree is gone") })

	reply, err := e.post("agt_"+challenger, threadPostArgs{Card: c.ID, Text: "@Developer why?"})
	require.NoError(t, err)
	assert.Equal(t, []Address{agentAddress(dev.ID)}, reply.Held)
	e.restart()
	held := e.a.store.wakeList(testWS)
	require.Len(t, held, 1)
	require.NotNil(t, held[0].Failing)

	held[0].Failing = new(held[0].Failing.Add(-reopenTime))
	require.NoError(t, e.a.store.putWake(t.Context(), testWS, held[0]))
	e.a.poke(testWS)

	testutil.Eventually(t, func() bool { return len(e.deliveredTo(challenger)) == 1 }, waitFor)
	assert.Contains(t, e.deliveredTo(challenger)[0], "its worktree is gone")
	last := e.a.tl.list(testWS, c.ID, 0, 1)
	require.Len(t, last, 1)
	assert.Equal(t, entryMark, last[0].Kind)
	assert.Empty(t, e.deliveredTo(author))
}

func TestPassesAtTheSameTimeDeliverAWakeOnce(t *testing.T) {
	e := newPullEnv(t)
	c := e.mergeCard("ship it", func(*Card) {})
	w := heldWake{ID: "fw_1", Card: c.ID, Run: "fs_dev", Agent: devAgent, Text: "look", At: e.a.now()}
	require.NoError(t, e.a.store.putWake(t.Context(), testWS, w))

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { e.a.passWake(t.Context(), testWS, w) })
	}
	wg.Wait()

	assert.Len(t, e.fx.Delivered(), 1)
	assert.Empty(t, e.a.store.wakeList(testWS))
}

func TestBoardChangeNeverReopensASession(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.developer("Dev")
	e.agent(agentWriteArgs{Name: "Tester", Roles: []string{"QA"}})
	c, author, _ := e.challenge(b, "card")
	e.closeSession(c.ID, author)

	require.NoError(t, e.a.store.putWake(t.Context(), testWS, heldWake{ID: "fw_1", Card: c.ID, Run: author, Text: "Board changed"}))
	e.a.poke(testWS)

	testutil.Eventually(t, func() bool { return len(e.a.store.wakeList(testWS)) == 0 }, waitFor)
	assert.Empty(t, e.fx.Reopened())
}

func TestLimitOfAWokenRunLeavesTheCardWorking(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.developer("Dev")
	e.agent(agentWriteArgs{Name: "Tester", Roles: []string{"QA"}})
	c, author, _ := e.challenge(b, "card")

	require.ErrorIs(t, e.a.limit(t.Context(), ExecEvent{Kind: execLimit, Workspace: testWS, Card: c.ID, Run: author}), errNoChange)

	assert.Equal(t, stateWorking, e.cardNow(c.ID).State)
}
