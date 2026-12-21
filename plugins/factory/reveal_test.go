package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRevealRefusesAnAgent(t *testing.T) {
	e := newPullEnv(t)
	card := e.card(e.board(), "dev", "Add a login", time.Now())

	_, err := revealCommand(e.a, t.Context(), agentCmd(revealArgs{Card: card.ID}), revealArgs{Card: card.ID})

	assert.EqualError(t, err, "only the user can reveal a page")
	assert.Empty(t, e.host.posted())
}

func TestRevealFocusesTheCardPageOfTheUserOrAPluginForThem(t *testing.T) {
	e := newPullEnv(t)
	card := e.card(e.board(), "dev", "Add a login", time.Now())
	viaAgents := userCmd(revealArgs{Card: card.ID})
	viaAgents.Via = "agents"

	_, err := revealCommand(e.a, t.Context(), viaAgents, revealArgs{Card: card.ID})
	require.NoError(t, err)
	_, err = revealCommand(e.a, t.Context(), userCmd(revealArgs{Page: "needs"}), revealArgs{Page: "needs"})
	require.NoError(t, err)

	assert.Equal(t, []hostPost{
		{Method: "ui.focus", Params: map[string]string{"workspaceId": testWS, "section": "factory", "slot": "factory.view/page/card:" + card.ID}},
		{Method: "ui.focus", Params: map[string]string{"workspaceId": testWS, "section": "factory", "slot": "factory.view/page/needs"}},
	}, e.host.posted())
}

func TestRevealTakesOneKnownTarget(t *testing.T) {
	e := newPullEnv(t)
	run := func(args revealArgs) error {
		_, err := revealCommand(e.a, t.Context(), userCmd(args), args)
		return err
	}

	assert.ErrorContains(t, run(revealArgs{}), "invalid_params")
	assert.ErrorContains(t, run(revealArgs{Card: "fc_1", Page: "needs"}), "invalid_params")
	assert.ErrorIs(t, run(revealArgs{Card: "fc_0000000000000000"}), errCardNotFound)
	assert.ErrorContains(t, run(revealArgs{Page: "../x"}), "invalid_params")
	assert.Empty(t, e.host.posted())
}

func TestRevealAcceptsPageIDsWithAQuery(t *testing.T) {
	e := newPullEnv(t)
	for _, page := range []string{"gate:fb_1:architect?card=fc_1", "morning?group=broken", "card:fc_1?moves=1"} {
		_, err := revealCommand(e.a, t.Context(), userCmd(revealArgs{Page: page}), revealArgs{Page: page})
		require.NoError(t, err, page)
	}
}
