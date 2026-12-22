package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

func TestNamesOpenTheGateOnlyWhileItWaits(t *testing.T) {
	a := newTestApp(t)
	a.exec = newFakeExecutor()
	b := a.testBoard(t)
	gated, _ := a.waitAtGate(t, b)
	states := map[string]Card{}
	for _, state := range []string{stateWorking, stateAsksYou, stateBlocked, stateDone, stateWontDo} {
		states[state] = a.testCard(t, b, "analyst", state)
	}

	out, err := namesCommand(a, t.Context(), pluginsdk.CommandRun{WorkspaceID: testWS})

	require.NoError(t, err)
	names := map[string]contract.Name{}
	for _, n := range out.(contract.Names).Items {
		names[n.Activity] = n
	}
	require.Len(t, names, 6)
	gate := names["factory:page/card:"+gated.ID]
	assert.Equal(t, "factory:page/gate:"+b.ID+":"+gated.Step+"?card="+gated.ID, gate.Open)
	assert.Equal(t, gated.Number, gate.Number)
	step, _ := stepOf(b, "analyst")
	want := map[string]contract.Name{
		stateWorking: {State: roleTitle(b, step)}, stateAsksYou: {State: roleTitle(b, step)}, stateBlocked: {State: roleTitle(b, step)},
		stateDone: {State: "Done", Ended: true}, stateWontDo: {State: "Won't do", Ended: true, Parked: true},
	}
	for state, c := range states {
		n := names["factory:page/card:"+c.ID]
		assert.Equal(t, want[state], contract.Name{State: n.State, Ended: n.Ended, Parked: n.Parked, Open: n.Open}, state)
	}
}
