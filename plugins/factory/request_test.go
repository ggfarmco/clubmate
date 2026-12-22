package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
)

type clock struct {
	at time.Time
}

func (c *clock) now() time.Time {
	return c.at
}

func newClock() *clock {
	return &clock{at: time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC)}
}

func TestAskPausesTheFallbackTimer(t *testing.T) {
	clk := newClock()
	a := newTestAppOn(t, newMemKV(), clk.now)
	c, _ := a.waitAtGate(t, a.testBoard(t))

	clk.at = clk.at.Add(18 * time.Minute)
	reply, err := a.answer(t, c.ID, answerAsk, "", "why a second store?")
	require.NoError(t, err)
	assert.True(t, reply.Request.Paused)
	assert.Equal(t, 42*time.Minute, reply.Request.PausedLeft)
	assert.Nil(t, reply.Request.Verdict)

	due, err := a.dueRequests(t.Context(), testWS, clk.at.Add(45*time.Minute), false, false)
	require.NoError(t, err)
	assert.Empty(t, due)
}

func TestFallbackDeadlineSurvivesARestart(t *testing.T) {
	clk := newClock()
	kv := newMemKV()
	a := newTestAppOn(t, kv, clk.now)
	c, before := a.waitAtGate(t, a.testBoard(t))

	restarted := newTestAppOn(t, kv, clk.now)
	after := restarted.store.requestsOf(testWS, c.ID)
	require.Len(t, after, 1)
	assert.Equal(t, before, after[0])

	late := clk.at.Add(61 * time.Minute)
	due, err := restarted.dueRequests(t.Context(), testWS, late, false, false)
	require.NoError(t, err)
	require.Len(t, due, 1)
	assert.Equal(t, Address("model:fable"), due[0].To)
	again, err := restarted.dueRequests(t.Context(), testWS, late.Add(time.Minute), false, false)
	require.NoError(t, err)
	assert.Empty(t, again)
}

func TestGiveBackReopensTheGateWithoutAFallback(t *testing.T) {
	clk := newClock()
	a := newTestAppOn(t, newMemKV(), clk.now)
	c, r := a.waitAtGate(t, a.testBoard(t))
	_, err := a.dueRequests(t.Context(), testWS, clk.at.Add(time.Hour), false, false)
	require.NoError(t, err)
	_, _, err = a.store.mutateGate(t.Context(), testWS, c.ID, func(_ *Card, put func(Request) Request) error {
		r, _ := a.store.request(testWS, r.ID)
		r.Run = "fs_fable"
		put(r)
		return nil
	})
	require.NoError(t, err)
	a.runOf = func(_, session string) (string, bool) { return "fs_fable", session == "agt_7" }
	args := verdictArgs{Request: r.ID, Verdict: verdictApprove, Notes: "the design keeps one store"}
	_, err = verdictCommand(a, t.Context(), agentCmd(args), args)
	require.NoError(t, err)
	decided, _ := a.store.card(testWS, c.ID)
	assert.Equal(t, "dev", decided.Step)
	assert.True(t, decided.Marks.DecidedForYou)

	read, err := markReadCommand(a, t.Context(), userCmd(cardArgs{Card: c.ID}), cardArgs{Card: c.ID})
	require.NoError(t, err)
	assert.True(t, read.(gateReply).Request.Read)

	_, err = giveBackCommand(a, t.Context(), agentCmd(cardArgs{Card: c.ID}), cardArgs{Card: c.ID})
	require.EqualError(t, err, "only the user can take a gate back")
	reply, err := giveBackCommand(a, t.Context(), userCmd(cardArgs{Card: c.ID}), cardArgs{Card: c.ID})
	require.NoError(t, err)
	opened := reply.(gateReply).Request
	assert.Equal(t, Request{ID: opened.ID, Card: c.ID, Step: "architect", Kind: requestGate, From: architect, To: userLocal, Decider: userLocal, Created: clk.at, GivenBack: true, Past: &PastDecision{By: "model:fable", At: clk.at, Kind: verdictApprove}}, opened)
	assert.Equal(t, "dev", reply.(gateReply).Card.Step)

	approved, err := a.answer(t, c.ID, verdictApprove, "", "")
	require.NoError(t, err)
	assert.Equal(t, "dev", approved.Card.Step)
	assert.Equal(t, opened.ID, approved.Request.ID)
}

func TestDraftBoardRefusesAutomationCards(t *testing.T) {
	a := newTestApp(t)
	b := a.testBoard(t)
	args := cardAddArgs{Board: b.ID, Title: "nightly", CronJob: "j1"}
	cron := userCmd(args)
	cron.Via = viaCron

	_, err := cardAddCommand(a, t.Context(), cron, args)
	require.EqualError(t, err, "this board is a draft: it takes only your own cards until you switch it on")
	mine := cardAddArgs{Board: b.ID, Title: "a trial card"}
	_, err = cardAddCommand(a, t.Context(), pluginsdk.CommandRun{WorkspaceID: testWS}, mine)
	require.NoError(t, err)
}
