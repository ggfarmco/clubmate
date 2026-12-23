package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const architect Address = "agent:fa_arch"

func (a *app) gateCard(t *testing.T, b Board, conditions ...string) Card {
	c, err := a.store.addCard(t.Context(), testWS, Card{Board: b.ID, Title: "card", Step: "architect", State: stateWorking, Conditions: conditions, Requester: userLocal, BroughtBy: userLocal})
	require.NoError(t, err)
	return c
}

func (a *app) waitAtGate(t *testing.T, b Board) (Card, Request) {
	c := a.gateCard(t, b, "architecture")
	c, _, err := a.advance(t.Context(), testWS, c.ID, "dev", architect, "")
	require.NoError(t, err)
	reqs := a.store.requestsOf(testWS, c.ID)
	require.Len(t, reqs, 1)
	return c, reqs[0]
}
