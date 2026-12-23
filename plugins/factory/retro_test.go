package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestCardReachingDoneByHandOrByAMoveStartsItsRetro(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	byHand := e.card(b, "qa", "Moved by hand", time.Now())
	byStep := e.card(b, "merge", "Moved by a step", time.Now())

	args := moveArgs{Card: byHand.ID, Step: "done"}
	_, err := moveCommand(e.a, t.Context(), userCmd(args), args)
	require.NoError(t, err)
	_, _, err = e.a.advance(t.Context(), testWS, byStep.ID, "done", userLocal, "")
	require.NoError(t, err)

	starts := e.starts(2)
	assert.ElementsMatch(t, []string{byHand.ID, byStep.ID}, []string{starts[0].Card, starts[1].Card})
	assert.Equal(t, []string{"retro", "retro"}, []string{starts[0].Step, starts[1].Step})

	var stale Retro
	testutil.Eventually(t, func() bool { stale, _ = e.a.store.retro(testWS, starts[0].Run); return stale.Started }, waitFor)
	stale.Started = false
	require.NoError(t, e.a.startRetroRun(withAction(t.Context()), testWS, stale))
	assert.Len(t, e.fx.Started(), 2)
}
