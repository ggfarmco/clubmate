package main

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAPartMovesOnlyWhileItsStepWaitsForTheUser(t *testing.T) {
	all := func(string) []string { return []string{"dev", partLandStep} }
	for name, tc := range map[string]struct {
		edit func(part, parent *Card, f *partMoveFacts)
		want []string
	}{
		"waits for the user": {want: all("")},
		"nobody can land":    {edit: func(_, _ *Card, f *partMoveFacts) { f.CanLand = false }, want: []string{"dev"}},
		"on the code step":   {edit: func(p, _ *Card, _ *partMoveFacts) { p.Step = "dev" }, want: []string{"qa", partLandStep}},
		"an agent asks":      {edit: func(_, _ *Card, f *partMoveFacts) { f.Asked = true }},
		"claimed":            {edit: func(_, _ *Card, f *partMoveFacts) { f.Claimed = true }},
		"at work":            {edit: func(p, _ *Card, _ *partMoveFacts) { p.State = stateWorking }},
		"queued":             {edit: func(p, _ *Card, _ *partMoveFacts) { p.State = stateQueued }},
		"blocked":            {edit: func(p, _ *Card, _ *partMoveFacts) { p.State = stateBlocked }},
		"left out":           {edit: func(p, _ *Card, _ *partMoveFacts) { p.Part.Left = &PartLeft{} }},
		"done":               {edit: func(p, _ *Card, _ *partMoveFacts) { p.State = stateDone }},
		"the card is back":   {edit: func(_, c *Card, _ *partMoveFacts) { c.State = stateQueued }},
	} {
		t.Run(name, func(t *testing.T) {
			live := developmentBoard()
			live.ID = "b"
			parent := Card{ID: "fc_1", Number: 1, Board: "b", State: stateParts, Branch: "factory/1"}
			b := partBoard(live, parent)
			part := Card{ID: "fc_1.1", Number: 1, Board: b.ID, Step: "qa", State: stateAsksYou, Part: &Part{Parent: "fc_1", N: 1}}
			f := partMoveFacts{CanLand: true}
			if tc.edit != nil {
				tc.edit(&part, &parent, &f)
			}
			want := slices.Clone(tc.want)
			if i := slices.Index(want, partLandStep); i >= 0 {
				land, _ := finalStep(b)
				want[i] = land.ID
			}
			require.Equal(t, want, partMoves(b, part, parent, f))
		})
	}
}

func TestMoveOfAPartRefusesDoneAndAgents(t *testing.T) {
	a := newTestApp(t)
	b := a.testBoard(t)
	parent := a.testCard(t, b, "dev", stateParts)
	part, err := a.store.addCard(t.Context(), testWS, Card{Board: partBoardID(b.ID, parent.ID), Title: "part", Step: "qa", State: stateAsksYou, Requester: userLocal, BroughtBy: userLocal, Part: &Part{Parent: parent.ID, N: 1}})
	require.NoError(t, err)
	move := func(step string, agent bool) error {
		args := moveArgs{Card: part.ID, Step: step, Why: "Once more"}
		cmd := userCmd(args)
		if agent {
			cmd = agentCmd(args)
		}
		_, err := moveCommand(a, t.Context(), cmd, args)
		return err
	}
	done, _ := doneStep(b)
	require.ErrorIs(t, move(done, false), errPartFollows)
	require.ErrorIs(t, move("dev", true), ErrPastGate)
	require.NoError(t, move("dev", false))
	require.ErrorIs(t, move("qa", false), errPartFollows)
}
