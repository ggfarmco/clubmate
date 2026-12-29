package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/factoryapi"
)

func TestADetachedCardComesBackToAPageOnlyWhenAsked(t *testing.T) {
	kv := newMemKV()
	a := newTestAppOn(t, kv, time.Now)
	c, err := a.store.addCard(t.Context(), testWS, Card{Board: a.testBoard(t).ID, Title: "Attach", Step: "architect", State: stateQueued, Requester: userLocal, BroughtBy: userLocal})
	require.NoError(t, err)
	page := factoryapi.PinPlace{Kind: placeWiki, Ref: "shop/notes.md", Title: "Notes"}
	attach := func(auto bool) factoryapi.Attached {
		args := attachArgs{Cards: []string{"#1"}, PinPlace: page, Auto: auto}
		cmd := agentCmd(args)
		cmd.Via = viaWiki
		out, err := attachCommand(a, t.Context(), cmd, args)
		require.NoError(t, err)
		return out.(factoryapi.Attached)
	}
	shown := func() int { return len(a.pins.list(func(p pin) bool { return p.at(testWS, page) })) }

	assert.Equal(t, []string{c.ID}, attach(true).Attached)
	off := detachArgs{Card: c.ID, PinPlace: page}
	_, err = detachCommand(a, t.Context(), agentCmd(off), off)
	require.ErrorIs(t, err, errUnpin)
	require.Equal(t, 1, shown())
	_, err = detachCommand(a, t.Context(), userCmd(off), off)
	require.NoError(t, err)

	a = newTestAppOn(t, kv, time.Now)
	assert.Equal(t, []factoryapi.Skipped{{Card: c.ID, Why: "the user detached it"}}, attach(true).Skipped)
	assert.Zero(t, shown())
	attach(false)
	assert.Equal(t, 1, shown())
	assert.NotEmpty(t, a.buildRefs(testWS, nil).Wiki[page.Ref][0].Board)
	assert.Empty(t, a.buildRefs("ws_other", nil).Wiki[page.Ref][0].Board, "the readers of another workspace have no right on this board")
}

func TestTheStateOfACardInWords(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local)
	day := now.AddDate(0, 0, -1)
	for want, c := range map[string]Card{
		"In progress":         {State: stateWorking},
		"Draft":               {State: stateQueued, Draft: true},
		"Done · Dec 22":       {State: stateDone, Landing: &Landing{At: day}},
		"Done · Dec 22, 2025": {State: stateDone, Landing: &Landing{At: day.AddDate(-1, 0, 0)}},
		"Done":                {State: stateDone},
		"Reverted · Dec 23":   {State: stateDone, Landing: &Landing{At: day, RevertedAt: now}},
		"Won't do":            {State: stateWontDo},
	} {
		word, _ := refState(c, nil, now)
		assert.Equal(t, want, word)
	}
}
