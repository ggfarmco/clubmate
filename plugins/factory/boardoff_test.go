package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestSwitchedOffBoardStartsNothingAndTakesAgentEdits(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	dev := e.developer("Dev")
	off := boardArgs{Board: b.ID}

	pending := boardWriteArgs{Board: b.ID, OutsideWakeCap: new(5)}
	_, err := boardWriteCommand(e.a, t.Context(), agentCmd(pending), pending)
	require.NoError(t, err)

	_, err = boardOffCommand(e.a, t.Context(), agentCmd(off), off)
	require.ErrorIs(t, err, errUserOnlyOff)
	_, err = boardOffCommand(e.a, t.Context(), userCmd(off), off)
	require.NoError(t, err)
	_, err = boardOffCommand(e.a, t.Context(), userCmd(off), off)
	require.ErrorIs(t, err, errBoardOff)

	c := e.card(b, "dev", "Wait for the switch", e.a.now())
	e.pull()
	testutil.Never(t, func() bool { return len(e.fx.Started()) > 0 }, quietTime)

	fill := fillArgs{Board: b.ID, Role: "developer", Filler: Address(addrAgent + ":" + dev.ID)}
	_, err = fillCommand(e.a, t.Context(), agentCmd(fill), fill)
	require.NoError(t, err)
	perDay := boardWriteArgs{Board: b.ID, PerDay: new(7)}
	_, err = boardWriteCommand(e.a, t.Context(), agentCmd(perDay), perDay)
	require.NoError(t, err)

	e.restart()
	now, _ := e.a.store.board(testWS, b.ID)
	assert.False(t, now.Live)
	require.NotNil(t, now.Pending)
	assert.Equal(t, 5, now.Pending.OutsideWakeCap)
	assert.Equal(t, 7, now.Pending.Automation.PerDay)

	out, err := boardOnCommand(e.a, t.Context(), userCmd(off), off)
	require.NoError(t, err)
	on := out.(boardOnReply)
	assert.Equal(t, 2, on.Board.Version)
	assert.Equal(t, 5, on.Board.OutsideWakeCap)
	assert.Equal(t, []Impact{{Card: c.ID, Number: c.Number, Now: "dev", After: "dev", Kind: impactKeeps}}, on.Impact)
	e.pull()
	e.starts(1)
}
