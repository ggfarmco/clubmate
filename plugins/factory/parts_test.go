package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
)

// A card that an older Clubmate cut keeps its parts to read. Nothing starts or changes them, and a card that was still in parts does not wait forever.
func TestThePartsOfAnOldCardAreOnlyRead(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	closed, cut := e.card(b, "dev", "Closed", time.Now()), e.card(b, "dev", "Still cut", time.Now())
	part := func(parent Card, state string) Card {
		p := Card{ID: parent.ID + ".1", Number: parent.Number, Title: "Part", Board: partBoardID(b.ID, parent.ID), Step: "dev", State: state, Part: &Part{Parent: parent.ID, N: 1, Lines: 200}}
		require.NoError(t, e.a.store.putCardLocked(t.Context(), testWS, &p, time.Now(), nil))
		return p
	}
	for c, state := range map[*Card]string{&closed: stateDone, &cut: stateParts} {
		c.State, c.Split = state, &Split{Made: true, Done: state == stateDone}
		require.NoError(t, e.a.store.putCardLocked(t.Context(), testWS, c, time.Now(), nil))
	}
	old, open := part(closed, stateQueued), part(cut, stateQueued)
	was := e.get(old.ID)

	e.restart()
	e.developer("Dev")
	e.a.poke(testWS)
	testutil.Eventually(t, func() bool { return e.get(cut.ID).State == stateBlocked }, waitFor)
	assert.Equal(t, whyPartsGone, e.get(cut.ID).Why)
	e.card(b, "dev", "New", time.Now())
	e.a.poke(testWS)
	assert.Equal(t, "New", e.get(e.starts(1)[0].Card).Title)

	for id, args := range map[string]map[string]any{
		cmdid.FactoryCardSet: {"card": old.ID, "wontDo": true},
		cmdid.FactoryMove:    {"card": open.ID, "step": "qa"},
		cmdid.FactoryBroken:  {"card": open.ID, "act": actMoreRounds},
	} {
		cmd := userCmd(args)
		cmd.ID = id
		_, err := e.a.command(t.Context(), nil, cmd)
		assert.ErrorIs(t, err, errPartHistory, id)
	}
	assert.Equal(t, was, e.get(old.ID))
	assert.Len(t, e.shown(closed.ID).Parts, 1)
}
