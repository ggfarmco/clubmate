package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
)

const testWS = "w"

func newTestApp(t *testing.T) *app {
	return newTestAppOn(t, newMemKV(), time.Now)
}

func newTestAppOn(t *testing.T, kv storage, now func() time.Time) *app {
	a := &app{pub: &fakePublisher{}, now: now}
	a.store = newStore(kv, a.now)
	a.tl = newTimeline(kv, a.now, a.boardOf)
	a.shareParts(kv)
	require.NoError(t, a.store.ensure(t.Context(), testWS))
	return a
}

func userCmd(args any) pluginsdk.CommandRun {
	raw, _ := json.Marshal(args)
	return pluginsdk.CommandRun{WorkspaceID: testWS, Args: raw}
}

func agentCmd(args any) pluginsdk.CommandRun {
	cmd := userCmd(args)
	cmd.Caller = "agt_7"
	cmd.Agent = true
	return cmd
}

func (a *app) testBoard(t *testing.T) Board {
	b, err := a.store.addBoard(t.Context(), testWS, developmentBoard())
	require.NoError(t, err)
	return b
}

func (a *app) testCard(t *testing.T, b Board, step, state string) Card {
	c, err := a.store.addCard(t.Context(), testWS, Card{Board: b.ID, Title: "card", Step: step, State: state, Requester: userLocal, BroughtBy: userLocal})
	require.NoError(t, err)
	return c
}

func TestBackMovePastItsCapNeedsYou(t *testing.T) {
	b := developmentBoard()
	c := Card{Step: "qa", State: stateWorking}
	for range 3 {
		e, err := moveCard(&c, b, "dev", userLocal, "fails")
		require.NoError(t, err)
		assert.Equal(t, entryMove, e.Kind)
		assert.True(t, e.Back)
		_, err = moveCard(&c, b, "qa", userLocal, "")
		require.NoError(t, err)
	}

	e, err := moveCard(&c, b, "dev", userLocal, "fails again")
	require.NoError(t, err)
	assert.Equal(t, entryMark, e.Kind)
	assert.Equal(t, stateCapReached, c.State)
	assert.Equal(t, "qa", c.Step)
	assert.Equal(t, 3, c.Loops["qa>dev"])
	assert.Equal(t, columnNeedsYou, cardColumn(c, b))
}

func TestStepDoneRefusesAMoveTheBoardDoesNotAllow(t *testing.T) {
	b := developmentBoard()
	c := Card{Step: "dev", State: stateWorking}
	before := c.clone()

	_, err := moveCard(&c, b, "done", userLocal, "")
	require.ErrorIs(t, err, ErrNotAllowed)
	assert.Equal(t, before, c)
}

func TestOnlyTheUserMovesPastAGate(t *testing.T) {
	a := newTestApp(t)
	b := a.testBoard(t)
	c := a.testCard(t, b, "analyst", stateQueued)
	args := moveArgs{Card: c.ID, Step: "dev"}

	_, err := moveCommand(a, t.Context(), agentCmd(args), args)
	require.EqualError(t, err, "only the user can move a card past the board's route")
	got, _ := a.store.card(testWS, c.ID)
	assert.Equal(t, "analyst", got.Step)

	_, err = moveCommand(a, t.Context(), userCmd(args), args)
	require.NoError(t, err)
	got, _ = a.store.card(testWS, c.ID)
	assert.Equal(t, "dev", got.Step)
	require.NotNil(t, got.Marks.SkippedByHand)
	assert.Equal(t, "architect", got.Marks.SkippedByHand.Gate)
	assert.Equal(t, userLocal, got.Marks.SkippedByHand.By)
	entries := a.tl.list(testWS, c.ID, 0, 10)
	require.Len(t, entries, 2)
	assert.Equal(t, Entry{Kind: entryMark, Text: markSkippedByHand, Step: "architect"}, Entry{Kind: entries[1].Kind, Text: entries[1].Text, Step: entries[1].Step})
}
