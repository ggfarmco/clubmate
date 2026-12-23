package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/boardwire"
)

func TestAChangedRuleSendsTheWaitingCardsAgain(t *testing.T) {
	e, _ := newStillEnv(t)
	b := e.mergeGate(time.Hour, opusModel)
	waits := e.toMerge(b, "Waits")
	e.a.testCard(t, b, "dev", stateBlocked)
	f := &boardFeed{a: e.a, ws: testWS, board: b.ID, wake: make(chan struct{}, 1), cards: map[string]bool{}}
	e.a.feeds.all[boardRef(testWS, b.ID)] = f

	e.setRisk(b, secretsRule)
	f.heldCards()

	assert.Equal(t, map[string]bool{waits.ID: true}, f.cards)
}

func TestAMacThatLostTheBoardDecidesAndLandsNothing(t *testing.T) {
	e := newTeamEnv(t)
	b := e.mergeGate(time.Hour, opusModel)
	c := e.toMerge(b, "Ship")
	e.share(b)
	e.a.stopWork()
	e.setRisk(b, secretsRule)
	_, _, err := e.a.store.mutateGate(t.Context(), testWS, c.ID, func(_ *Card, put func(Request) Request) error {
		r := e.openRequests(c.ID)[0]
		r.WaitsForLimit = true
		put(r)
		return nil
	})
	require.NoError(t, err)
	ctx, ok := e.a.loopAction(t.Context(), testWS, b.ID)
	require.True(t, ok)
	require.Len(t, e.places(""), 1)

	e.a.stopEngine(t.Context(), testWS, b.ID, stopMoved)
	assert.Empty(t, e.places(""), "a new card cannot go there")
	was, card := e.openRequests(c.ID), e.cardNow(c.ID)
	e.sleep(2 * time.Hour)
	e.goAway()
	e.a.tick(t.Context(), testWS)
	assert.Equal(t, was, e.openRequests(c.ID))
	assert.Equal(t, card, e.cardNow(c.ID))

	_, err = e.a.landRun(ctx, testWS, card, b, "main")
	require.ErrorAs(t, err, &engineElsewhere{})
	said := e.mayLand(mayLandArgs{Card: c.ID, Into: "main"})
	assert.False(t, said.OK)
	assert.Contains(t, said.Text, "Stop here and do not try again")
	e.quiet(e.fx)
}

func TestACardThatGoesToABoardOfThisMacLeavesTheServer(t *testing.T) {
	e := newTeamEnv(t)
	b, own := e.mergeGate(time.Hour, opusModel), e.board()
	c := e.toMerge(b, "A secret plan")
	e.share(b)
	request := boardwire.KindRequest + "/" + e.openRequests(c.ID)[0].ID
	require.Contains(t, e.there(b.ID), request)

	_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error { c.Board = own.ID; return nil })
	require.NoError(t, err)

	testutil.Eventually(t, func() bool { return e.same(b.ID) }, waitFor)
	there := e.there(b.ID)
	assert.NotContains(t, there, boardwire.KindCard+"/"+c.ID)
	assert.NotContains(t, there, request)
}
