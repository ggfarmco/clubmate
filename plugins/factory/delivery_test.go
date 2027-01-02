package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const askLeft = 40 * time.Minute

type askEnv struct {
	*pullEnv
	clk *syncClock
	b   Board
}

func newAskEnv(t *testing.T) *askEnv {
	e, clk := newClockEnv(t)
	b := e.board()
	e.agent(agentWriteArgs{Name: "Archie", Roles: []string{"Architect"}})
	return &askEnv{pullEnv: e, clk: clk, b: b}
}

func (e *askEnv) reload() {
	e.a.stopWork()
	e.a = newTestAppOn(e.t, e.kv, e.clk.now)
	e.a.wire(e.fx, e.host)
	e.t.Cleanup(e.a.stopWork)
	e.a.startLoop()
}

func (e *askEnv) by(run string) string { return "agt_" + run }

func (e *askEnv) endStep(run, card, next, notes string) {
	e.t.Helper()
	args := stepDoneArgs{Card: card, Next: next, Notes: notes, Conditions: []string{"architecture"}, briefArgs: briefArgs{Now: "The step is done."}}
	cmd := agentCmd(args)
	cmd.Caller = e.by(run)
	_, err := stepDoneCommand(e.a, e.t.Context(), cmd, args)
	require.NoError(e.t, err)
}

func (e *askEnv) atGate() (Card, string) {
	c := e.card(e.b, "architect", "Search", e.clk.now())
	e.a.poke(testWS)
	run := e.starts(len(e.fx.Started()) + 1)[len(e.fx.Started())-1].Run
	testutil.Eventually(e.t, func() bool { cl, _ := e.a.store.claim(testWS, c.ID); return cl.Started }, waitFor)
	e.endStep(run, c.ID, "dev", "The plan is ready")
	return e.now(c), run
}

func (e *askEnv) now(c Card) Card {
	c, _ = e.a.store.card(testWS, c.ID)
	return c
}

func (e *askEnv) post(card, text string) Entry {
	e.t.Helper()
	args := threadPostArgs{Card: card, Text: text}
	out, err := threadPostCommand(e.a, e.t.Context(), userCmd(args), args)
	require.NoError(e.t, err)
	return out.(*threadPostReply).Entry
}

func (e *askEnv) says(run, card, text string) {
	e.t.Helper()
	args := threadPostArgs{Card: card, Text: text}
	cmd := agentCmd(args)
	cmd.Caller = e.by(run)
	_, err := threadPostCommand(e.a, e.t.Context(), cmd, args)
	require.NoError(e.t, err)
}

func (e *askEnv) told(run string, n int) {
	e.t.Helper()
	got := func() int {
		return len(slices.DeleteFunc(e.fx.Delivered(), func(d Delivery) bool { return d.Run != run }))
	}
	testutil.Eventually(e.t, func() bool {
		sending := false
		e.a.sending.Range(func(_, _ any) bool { sending = true; return false })
		return !sending && got() >= n
	}, waitFor)
	assert.Equal(e.t, n, got())
}

func (e *askEnv) answer(args gateAnswerArgs) {
	e.t.Helper()
	require.NoError(e.t, e.a.answerGate(e.t, args))
	e.a.poke(testWS)
}

func (e *askEnv) gate(c Card) Request {
	e.t.Helper()
	r, ok := e.a.store.waitingGate(testWS, e.now(c))
	require.True(e.t, ok)
	return r
}

func (e *askEnv) paused(c Card, want bool) {
	e.t.Helper()
	testutil.Eventually(e.t, func() bool { return e.gate(c).Paused == want }, waitFor)
}

func (e *askEnv) outcome(c Card, post, want string) {
	e.t.Helper()
	testutil.Eventually(e.t, func() bool {
		d, _ := e.a.store.delivery(testWS, c.ID, post)
		if len(d.To) == 0 {
			return want == "nobody"
		}
		return d.To[0].Outcome == want
	}, waitFor)
}

func TestAPostAtTheUsersGateReachesTheAgentThatBroughtTheCard(t *testing.T) {
	for name, ask := range map[string]func(e *askEnv, c Card) string{
		"post": func(e *askEnv, c Card) string { return e.post(c.ID, "Why this way?").ID },
		"ask": func(e *askEnv, c Card) string {
			e.answer(gateAnswerArgs{Card: c.ID, Verdict: answerAsk, Notes: "Why this way?"})
			return e.a.tl.list(testWS, c.ID, 0, 1)[0].ID
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAskEnv(t)
			c, run := e.atGate()
			e.clk.advance(time.Hour - askLeft)

			post := ask(e, c)
			e.told(run, 1)
			e.paused(c, true)
			assert.Equal(t, askLeft, e.gate(c).PausedLeft)
			assert.Nil(t, e.gate(c).Deadline)

			e.reload()
			e.clk.advance(2 * time.Hour)
			require.NoError(t, e.a.tl.load(t.Context(), testWS, c.ID))
			e.says(run, c.ID, "Because of the index")
			e.outcome(c, post, gotReplied)
			assert.Equal(t, "architect", e.now(c).Step)
			e.paused(c, false)
			require.NotNil(t, e.gate(c).Deadline)
			assert.Equal(t, askLeft, e.gate(c).Deadline.Sub(e.clk.now()))
			note, _ := e.a.stepSummary(testWS, c, "architect")
			assert.Equal(t, "The plan is ready", note.Text)
		})
	}
}

func TestOnlyTheAskedAgentStartsTheTimerAgain(t *testing.T) {
	e := newAskEnv(t)
	c, run := e.atGate()
	first := e.post(c.ID, "Why this way?")
	e.told(run, 1)

	args := threadPostArgs{Card: c.ID, Text: "By the way"}
	_, err := threadPostCommand(e.a, t.Context(), agentCmd(args), args)
	require.NoError(t, err)
	e.paused(c, true)

	e.clk.advance(answerTime)
	e.tick()
	e.outcome(c, first.ID, gotFailed)
	e.paused(c, true)

	ask := threadAskArgs{Card: c.ID, Post: first.ID, Run: run}
	for range 2 {
		_, err = threadAskCommand(e.a, t.Context(), userCmd(ask), ask)
		require.NoError(t, err)
	}
	e.told(run, 2)
	e.says(run, c.ID, "Because of the index")
	e.paused(c, false)
	e.outcome(c, first.ID, gotReplied)
}

func TestAPostOnAWorkingCardWakesNobodyUntilTheUserAsks(t *testing.T) {
	e := newAskEnv(t)
	c := e.card(e.b, "architect", "Search", e.clk.now())
	e.a.poke(testWS)
	run := e.starts(1)[0].Run

	post := e.post(c.ID, "No order number in the subject")
	e.told(run, 0)
	e.outcome(c, post.ID, "nobody")

	before := e.a.tl.count(testWS, c.ID)
	ask := threadAskArgs{Card: c.ID, Post: post.ID, Run: run}
	_, err := threadAskCommand(e.a, t.Context(), userCmd(ask), ask)
	require.NoError(t, err)
	e.told(run, 1)
	assert.Equal(t, before, e.a.tl.count(testWS, c.ID))
	e.endStep(run, c.ID, "dev", "Done")
	e.outcome(c, post.ID, gotHanded)
}

func TestAnAnswerDoesNotReplaceTheResult(t *testing.T) {
	e := newAskEnv(t)
	b := twoCodeBoard()
	b.Steps[4].Gate = &Gate{Decider: userLocal}
	b, err := e.a.store.addBoard(t.Context(), testWS, b, Editor{By: userLocal})
	require.NoError(t, err)
	e.agent(agentWriteArgs{Name: "Quinn", Roles: []string{"QA"}})
	c := e.card(b, "qa", "Search", e.clk.now())
	e.a.poke(testWS)
	run := e.starts(1)[0].Run
	testutil.Eventually(t, func() bool { cl, _ := e.a.store.claim(testWS, c.ID); return cl.Started }, waitFor)
	const result = "14 cases pass"
	e.endStep(run, c.ID, "merge", result)

	talk := func(step string, asked int) {
		t.Helper()
		require.Equal(t, step, e.now(c).Step)
		e.post(c.ID, "And with no stock?")
		e.told(run, asked)
		e.says(run, c.ID, "I look")
		e.says(run, c.ID, "It shows a message")
		note, _ := e.a.stepSummary(testWS, c, step)
		assert.Equal(t, result, note.Text)
	}
	talk("qa", 1)
	e.answer(gateAnswerArgs{Card: c.ID, Verdict: verdictApprove})
	talk("merge", 2)

	handed := handoverText(b, c.ID, handoverPosts(b, e.a.tl.list(testWS, c.ID, 0, 50), "fs_lander"), handoverChars)
	for _, text := range []string{result, "And with no stock?", "It shows a message"} {
		assert.Contains(t, handed, text)
	}
}

func TestTheNextStepGetsACommentNobodyGot(t *testing.T) {
	e := newAskEnv(t)
	e.agent(agentWriteArgs{Name: "Devon", Roles: []string{"Developer"}})
	e.agent(agentWriteArgs{Name: "Quinn", Roles: []string{"QA"}})
	c := e.card(e.b, "architect", "Search", e.clk.now())
	e.a.poke(testWS)
	run := e.starts(1)[0].Run
	testutil.Eventually(t, func() bool { cl, _ := e.a.store.claim(testWS, c.ID); return cl.Started }, waitFor)
	var posts []Entry
	for _, word := range []string{"oldest ", "second ", "third ", "newest "} {
		posts = append(posts, e.post(c.ID, word+strings.Repeat("x", 3900)))
	}
	for range threadEntries + 5 {
		e.says(run, c.ID, "I look")
	}
	e.reload()

	got := func(i int) delivery { d, _ := e.a.store.delivery(testWS, c.ID, posts[i].ID); return d }
	e.fx.Set(func(f *fakeExecutor) { f.StartErr = errors.New("no session") })
	e.endStep(run, c.ID, "dev", "The plan is ready")
	e.answer(gateAnswerArgs{Card: c.ID, Verdict: verdictApprove})
	e.starts(2)
	testutil.Eventually(t, func() bool { cl, _ := e.a.store.claim(testWS, c.ID); return cl.Fails == 1 }, waitFor)
	assert.True(t, got(3).unread())

	e.fx.Set(func(f *fakeExecutor) { f.StartErr = nil })
	e.clk.advance(pullTick)
	e.tick()
	dev := e.starts(3)[2]
	assert.Equal(t, 1, strings.Count(dev.Prompt, "newest x"))
	assert.NotContains(t, dev.Prompt, "oldest x")
	assert.Contains(t, dev.Prompt, "1 comment did not fit")
	testutil.Eventually(t, func() bool { return got(0).Pointed != "" }, waitFor)
	assert.Equal(t, "dev", got(3).Included)
	assert.Empty(t, got(0).Included)

	e.endStep(dev.Run, c.ID, "qa", "Done")
	assert.NotContains(t, e.starts(4)[3].Prompt, "that no agent got")
}
