package main

import (
	"encoding/json"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/plugins/internal/backlogapi"
)

const devAgent Address = "agent:fa_dev"

func (f *fakeExecutor) landed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.Lands)
}

func published(a *app, topic string) []json.RawMessage {
	pub := a.pub.(*fakePublisher)
	pub.mu.Lock()
	defer pub.mu.Unlock()
	var out []json.RawMessage
	for i, got := range pub.topics {
		if got == topic {
			out = append(out, pub.body[i])
		}
	}
	return out
}

func (e *pullEnv) mergeCard(title string, fn func(*Card)) Card {
	c, err := e.a.store.addCard(e.t.Context(), testWS, Card{Board: e.board0().ID, Title: title, Step: "merge", State: stateBlocked, Since: time.Now(), Requester: userLocal, BroughtBy: userLocal})
	require.NoError(e.t, err)
	require.NoError(e.t, e.a.rememberRun(e.t.Context(), testWS, c.ID, pastRun{Run: "fs_dev", Step: "dev", Agent: devAgent}))
	c, err = e.a.store.mutateCard(e.t.Context(), testWS, c.ID, func(c *Card) error {
		c.State = stateQueued
		fn(c)
		return nil
	})
	require.NoError(e.t, err)
	return c
}

func (e *pullEnv) board0() Board {
	boards := e.a.store.boards(testWS)
	if len(boards) > 0 {
		return boards[0]
	}
	return e.board()
}

func TestPassesAtTheSameTimeAskForOneLanding(t *testing.T) {
	e := newPullEnv(t)
	c := e.mergeCard("ship it", func(c *Card) { c.Landing = &Landing{Go: true} })

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { assert.NoError(t, e.a.requestLanding(t.Context(), t.Context(), testWS, c)) })
	}
	wg.Wait()
	assert.NoError(t, e.a.requestLanding(t.Context(), t.Context(), testWS, c))

	assert.Equal(t, []string{"fs_dev>main"}, e.fx.landed())
}

func TestFinalGateNoneAsksTheCodeRunToLand(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	c := e.card(b, "security", "ship it", time.Now())
	require.NoError(t, e.a.rememberRun(t.Context(), testWS, c.ID, pastRun{Run: "fs_dev", Step: "dev", Agent: devAgent}))

	moved, _, err := e.a.advance(t.Context(), testWS, c.ID, "merge", devAgent, "")
	require.NoError(t, err)
	e.a.poke(testWS)

	testutil.Eventually(t, func() bool { return e.cardNow(c.ID).State == stateWorking }, waitFor)
	assert.Equal(t, []string{"fs_dev>main"}, e.fx.landed())
	assert.Equal(t, "merge", moved.Step)
	got := e.cardNow(c.ID)
	assert.True(t, got.Landing.Asked)
	assert.True(t, got.Landing.Gateless)
	assert.Equal(t, map[string]bool{sessionOf("fs_dev"): true}, landers(got, nil))
	assert.Equal(t, columnMerge, e.a.withColumn(testWS, got).Column)
	assert.Empty(t, e.fx.Started())
}

func TestLandedMovesTheCardToDoneAndClosesItsTask(t *testing.T) {
	e := newPullEnv(t)
	c := e.mergeCard("Ship", func(c *Card) {
		c.Backlog, c.State = 12, stateWorking
		c.Landing = &Landing{Go: true, Asked: true, Gateless: true}
	})

	e.fx.Push(ExecEvent{Kind: execLanded, Workspace: testWS, Card: c.ID, Run: "fs_dev", Commit: "abc123def4567890"})

	testutil.Eventually(t, func() bool { return e.cardNow(c.ID).State == stateDone }, waitFor)
	got := e.cardNow(c.ID)
	assert.Equal(t, "done", got.Step)
	assert.Equal(t, "abc123def4567890", got.Landing.Commit)
	testutil.Eventually(t, func() bool { return len(published(e.a, topicCardDone)) == 1 }, waitFor)
	done := published(e.a, topicCardDone)
	assert.JSONEq(t, `{"workspace":"w","card":"`+c.ID+`","board":"`+c.Board+`","commit":"abc123def4567890","wontDo":false}`, string(done[0]))
	sent := e.synced(func(c backlogapi.Card) bool { return c.Ended != "" })
	assert.Equal(t, 12, sent.Task)
	assert.Equal(t, backlogapi.WhyDone, sent.Ended)
	assert.Equal(t, "abc123def", sent.Commit)
	require.NoError(t, e.a.tl.load(t.Context(), testWS, c.ID))
	texts := []string{}
	for _, en := range e.a.tl.list(testWS, c.ID, 0, 10) {
		texts = append(texts, en.Text)
	}
	assert.Contains(t, texts, "landed abc123def")
	assert.Equal(t, map[string]bool{sessionOf("fs_dev"): true}, landers(Card{}, e.a.tl.list(testWS, c.ID, 0, 10)), "a card that landed before the runs were stored")
	testutil.Eventually(t, func() bool {
		return slices.ContainsFunc(e.a.store.retroList(testWS), func(r Retro) bool { return r.Card == c.ID })
	}, waitFor)
}

func TestTwoRefusedLandingsBlockTheCard(t *testing.T) {
	e := newPullEnv(t)
	c := e.mergeCard("Ship", func(c *Card) {
		c.State = stateWorking
		c.Landing = &Landing{Go: true, Asked: true}
	})

	e.fx.Push(ExecEvent{Kind: execLandRefused, Workspace: testWS, Card: c.ID, Run: "fs_dev", Text: "git_test failed"})
	testutil.Eventually(t, func() bool {
		got := e.cardNow(c.ID)
		return len(e.fx.landed()) == 1 && got.State == stateWorking && got.Landing.Asked
	}, waitFor)
	assert.Equal(t, 1, e.cardNow(c.ID).Landing.Refused)

	e.fx.Push(ExecEvent{Kind: execLandRefused, Workspace: testWS, Card: c.ID, Run: "fs_dev", Text: "git_test failed again"})

	testutil.Eventually(t, func() bool { return e.cardNow(c.ID).State == stateBlocked }, waitFor)
	assert.Equal(t, whyRefusedTwice+"git_test failed again", e.cardNow(c.ID).Why)
	testutil.Never(t, func() bool { return len(e.fx.landed()) > 1 }, quietTime)
}

func TestLandingStateSurvivesARestart(t *testing.T) {
	e := newPullEnv(t)
	c := e.mergeCard("Ship", func(c *Card) {
		c.State = stateWorking
		c.Landing = &Landing{Go: true, Asked: true, Refused: 1}
	})

	e.restart()

	got := e.cardNow(c.ID)
	assert.Equal(t, &Landing{Go: true, Asked: true, Refused: 1}, got.Landing)
	testutil.Never(t, func() bool { return len(e.fx.landed()) > 0 }, quietTime)
	e.fx.Push(ExecEvent{Kind: execLandRefused, Workspace: testWS, Card: c.ID, Run: "fs_dev", Text: "again"})
	testutil.Eventually(t, func() bool { return e.cardNow(c.ID).State == stateBlocked }, waitFor)
}

func TestRevertStartsTheDevelopersRunOnANewBranchAndLands(t *testing.T) {
	e := newPullEnv(t)
	e.developer("Dev")
	c := e.mergeCard("Ship", func(c *Card) {
		c.State = stateDone
		c.Landing = &Landing{Commit: "abc123def4567890", At: time.Now()}
	})
	args := revertArgs{Card: c.ID}

	_, err := revertCommand(e.a, t.Context(), agentCmd(args), args)
	require.Error(t, err)
	_, err = revertCommand(e.a, t.Context(), userCmd(args), args)
	require.NoError(t, err)

	starts := e.starts(1)
	assert.Equal(t, "factory/revert-"+itoa(c.Number)+"-abc123def", starts[0].Branch)
	assert.Equal(t, c.ID+revertSuffix, starts[0].Card)
	assert.Contains(t, starts[0].Prompt, "git revert abc123def4567890")
	assert.Equal(t, []string{starts[0].Run + ">main"}, e.fx.landed())
	assert.True(t, e.cardNow(c.ID).Landing.Reverted)
	_, err = revertCommand(e.a, t.Context(), userCmd(args), args)
	assert.ErrorIs(t, err, errAlreadyReverted)
	require.NoError(t, e.a.tl.load(t.Context(), testWS, c.ID))
	last := e.a.tl.list(testWS, c.ID, 0, 1)
	assert.Equal(t, markReverted, last[0].Text)
}

func TestMovingACardBackDropsItsLandingRequest(t *testing.T) {
	e := newPullEnv(t)
	e.developer("Dev")
	c := e.mergeCard("Ship", func(c *Card) {
		c.State = stateBlocked
		c.Landing = &Landing{Go: true, Refused: maxLandRefusals}
	})

	args := moveArgs{Card: c.ID, Step: "dev"}
	_, err := moveCommand(e.a, t.Context(), userCmd(args), args)
	require.NoError(t, err)

	assert.Nil(t, e.cardNow(c.ID).Landing)
	testutil.Never(t, func() bool { return len(e.fx.landed()) > 0 }, quietTime)
}

func itoa(n int) string {
	return strconv.Itoa(n)
}

func TestSessionLandQueueBecomesLandEvents(t *testing.T) {
	h := newFakeAgentsHost()
	e := newTestExecutor(t, h)
	_, err := e.StartStep(t.Context(), codeStep("fs_a", "fc_1"))
	require.NoError(t, err)
	assert.Equal(t, execStarted, nextEvent(t, e).Kind)
	session := sessionOf("fs_a")
	require.NoError(t, e.Land(t.Context(), "fs_a", "main"))

	h.setRow(session, map[string]any{"status": "running", "landQueue": map[string]any{"state": "waiting", "why": "behind 2"}})
	e.busEvent(t.Context(), changed(session))
	waits := nextEvent(t, e)
	assert.Equal(t, execLandWaits, waits.Kind)
	assert.Equal(t, "waiting behind 2", waits.Text)

	h.setRow(session, map[string]any{"status": "running"})
	e.busEvent(t.Context(), changed(session))
	h.setRow(session, map[string]any{"status": "done", "landing": map[string]any{"verdict": "reviewing"}})
	e.busEvent(t.Context(), changed(session))
	h.setRow(session, map[string]any{"status": "done", "landing": map[string]any{"verdict": "changes", "asking": true}})
	e.busEvent(t.Context(), changed(session))
	h.setRow(session, map[string]any{"status": "done", "landQueue": map[string]any{"state": "waiting", "why": "behind 1"}})
	e.busEvent(t.Context(), changed(session))
	assert.Equal(t, execQuiet, nextEvent(t, e).Kind)
	assert.Equal(t, "waiting behind 1", nextEvent(t, e).Text)
	e.refuseGrace = time.Hour
	h.setRow(session, map[string]any{"status": "done", "landing": map[string]any{"verdict": "changes"}})
	e.busEvent(t.Context(), changed(session))
	h.setRow(session, map[string]any{"status": "done", "landQueue": map[string]any{"state": "waiting", "why": "behind 3"}})
	e.busEvent(t.Context(), changed(session))
	assert.Equal(t, "waiting behind 3", nextEvent(t, e).Text)
	e.refuseGrace = 0
	h.setRow(session, map[string]any{"status": "done", "landing": map[string]any{"verdict": "changes"}})
	e.busEvent(t.Context(), changed(session))
	assert.Equal(t, execLandRefused, nextEvent(t, e).Kind)

	require.NoError(t, e.Land(t.Context(), "fs_a", "main"))
	h.setRow(session, map[string]any{"status": "closed"})
	e.busEvent(t.Context(), changed(session))
	failed := nextEvent(t, e)
	assert.Equal(t, execFailed, failed.Kind)
	assert.Equal(t, execEnded, nextEvent(t, e).Kind)
}

func TestNoOpenCodeRunStartsTheDevelopersRunAndAsksItToLand(t *testing.T) {
	e := newPullEnv(t)
	e.developer("Dev")
	c := e.mergeCard("Ship", func(c *Card) { c.Branch, c.State = "factory/1-ship", stateBlocked })
	require.NoError(t, e.a.store.endPast(t.Context(), testWS, c.ID, "fs_dev"))
	_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error {
		c.Landing, c.State = &Landing{Go: true}, stateQueued
		return nil
	})
	require.NoError(t, err)
	e.a.poke(testWS)

	starts := e.starts(1)
	testutil.Eventually(t, func() bool { return e.cardNow(c.ID).State == stateWorking }, waitFor)
	assert.Equal(t, []string{starts[0].Run + ">main"}, e.fx.landed())
	assert.Equal(t, "factory/1-ship", starts[0].Branch)
}

func TestLandingRunSurvivesAnExecutorRestart(t *testing.T) {
	h := newFakeAgentsHost()
	first := newTestExecutor(t, h)
	_, err := first.StartStep(t.Context(), codeStep("fs_a", "fc_1"))
	require.NoError(t, err)
	assert.Equal(t, execStarted, nextEvent(t, first).Kind)
	session := sessionOf("fs_a")
	require.NoError(t, first.Land(t.Context(), "fs_a", "main"))
	h.setRow(session, map[string]any{"status": "running"})
	first.busEvent(t.Context(), changed(session))

	again := newTestExecutor(t, h)
	h.setRow(session, map[string]any{"status": "done"})
	again.busEvent(t.Context(), changed(session))

	assert.Equal(t, execQuiet, nextEvent(t, again).Kind)
	assert.Equal(t, execLandRefused, nextEvent(t, again).Kind)
}

func TestFailedLandingBlocksWithTheLandReasonOnly(t *testing.T) {
	e := newPullEnv(t)
	c := e.mergeCard("ship it", func(c *Card) {
		c.Landing = &Landing{Go: true, Asked: true}
		c.State = stateWorking
	})
	func() {
		defer e.a.store.lock(testWS)()
		require.NoError(t, e.a.store.setClaimLocked(t.Context(), testWS, claim{Card: c.ID, Step: "merge", Agent: devAgent, Run: "fs_dev", Started: true}))
	}()

	e.fx.Push(ExecEvent{Kind: execFailed, Workspace: testWS, Card: c.ID, Run: "fs_dev", Text: landClosedText})

	testutil.Eventually(t, func() bool { return e.cardNow(c.ID).State == stateBlocked }, waitFor)
	got := e.cardNow(c.ID)
	assert.Equal(t, whyLandFailed+landClosedText, got.Why)
	assert.False(t, got.Landing.Asked)
}
