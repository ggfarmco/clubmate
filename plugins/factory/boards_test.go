package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func (e *pullEnv) titled(title string) Board {
	b, err := e.a.store.mutateBoard(e.t.Context(), testWS, e.board().ID, Editor{By: userLocal}, func(b *Board) error { b.Title = title; return nil })
	require.NoError(e.t, err)
	return b
}

func (e *pullEnv) got(id string) Card {
	c, ok := e.a.store.card(testWS, id)
	require.True(e.t, ok)
	return c
}

func (e *pullEnv) waits(id, want string) {
	testutil.Eventually(e.t, func() bool { return e.got(id).Waits == want }, waitFor)
}

func (e *pullEnv) state(id, want string) {
	testutil.Eventually(e.t, func() bool { return e.got(id).State == want }, waitFor)
}

func TestAnAgentOnTwoBoardsKeepsItsLimitAndTakesTurns(t *testing.T) {
	e := newPullEnv(t)
	two, start := 2, time.Now().Add(-time.Hour)
	shop, pay := e.titled("Storefront"), e.titled("Checkout")
	busy := e.card(shop, "dev", "Busy", start)
	ag := e.agent(agentWriteArgs{Name: "Dev-1", Roles: []string{"Developer"}, CardsAtOnce: &two})
	e.state(busy.ID, stateWorking)

	e.a.stopWork()
	old, young := e.card(shop, "dev", "Old", start.Add(time.Minute)), e.card(pay, "dev", "Young", start.Add(2*time.Minute))
	e.a = e.start()
	e.a.poke(testWS)
	e.state(young.ID, stateWorking)
	e.waits(old.ID, "Dev-1 busy with #"+cardNo(busy)+" and #"+cardNo(young)+" on Checkout")

	one, each := 1, cardsPerBoard
	e.agent(agentWriteArgs{Agent: ag.ID, Name: ag.Name, Roles: ag.Roles, CardsAtOnce: &one, CardsPer: &each})
	e.waits(old.ID, "Dev-1 busy with #"+cardNo(busy))
	assert.Equal(t, stateQueued, e.got(old.ID).State)
}
