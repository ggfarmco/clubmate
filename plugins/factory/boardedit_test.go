package main

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLiveChangeKeepsTheCurrentStepAndAsksForRemovedSteps(t *testing.T) {
	a := newTestApp(t)
	b := a.testBoard(t)
	on := boardArgs{Board: b.ID}
	_, err := boardOnCommand(a, t.Context(), userCmd(on), on)
	require.NoError(t, err)
	cardA := a.testCard(t, b, "qa", stateWorking)
	cardB := a.testCard(t, b, "security", stateWorking)

	next := developmentBoard()
	next.Steps = slices.DeleteFunc(next.Steps, func(s Step) bool { return s.ID == "security" })
	next.Steps = slices.Insert(next.Steps, 4, Step{ID: "sec2", Role: "security", Column: columnProgress, Kind: "review", Code: true})
	next.Moves = []Move{
		{From: "analyst", To: "architect"},
		{From: "architect", To: "dev"},
		{From: "dev", To: "qa"},
		{From: "qa", To: "sec2"},
		{From: "sec2", To: "merge"},
		{From: "merge", To: "done"},
		{From: "qa", To: "dev", Back: true, Cap: 3},
		{From: "sec2", To: "dev", Back: true, Cap: 3},
	}
	steps := stepArgs(next.Steps)
	write := boardWriteArgs{Board: b.ID, Steps: &steps, Moves: &next.Moves}
	_, err = boardWriteCommand(a, t.Context(), agentCmd(write), write)
	require.NoError(t, err)
	stored, _ := a.store.board(testWS, b.ID)
	assert.True(t, hasStep(stored, "security"))
	require.NotNil(t, stored.Pending)

	reply, err := boardOnCommand(a, t.Context(), userCmd(on), on)
	require.NoError(t, err)
	got := reply.(boardOnReply)
	assert.Equal(t, 2, got.Board.Version)
	assert.Nil(t, got.Board.Pending)
	assert.ElementsMatch(t, []Impact{
		{Card: cardA.ID, Number: cardA.Number, Now: "qa", After: "qa", Kind: impactNextMoveChanges},
		{Card: cardB.ID, Number: cardB.Number, Now: "security", Kind: impactStepRemoved},
	}, got.Impact)

	gotA, _ := a.store.card(testWS, cardA.ID)
	assert.Equal(t, "qa", gotA.Step)
	assert.Equal(t, stateWorking, gotA.State)
	assert.Equal(t, 0, gotA.BoardVersion)
	gotB, _ := a.store.card(testWS, cardB.ID)
	assert.Equal(t, stateAsksYou, gotB.State)
	assert.Equal(t, askBoardChanged, gotB.Ask)
	assert.Equal(t, columnNeedsYou, cardColumn(gotB, got.Board))

	moved := gotA.clone()
	_, err = moveCard(&moved, got.Board, "security", userLocal, "")
	require.ErrorIs(t, err, ErrNotAllowed)
	_, err = moveCard(&moved, got.Board, "sec2", userLocal, "")
	require.NoError(t, err)
	assert.Equal(t, 2, moved.BoardVersion)
}

func TestTrialFindsAnUnfilledRoleAndAMissingCap(t *testing.T) {
	a := newPullEnv(t).a
	b := a.testBoard(t)
	roles := slices.Clone(b.Roles)
	for i := range roles {
		if roles[i].ID != "developer" && roles[i].Filler == "" {
			roles[i].Filler = "model:fable"
		}
	}
	moves := slices.Clone(b.Moves)
	for i := range moves {
		if moves[i].From == "qa" && moves[i].To == "analyst" {
			moves[i].Cap = 0
		}
	}
	write := boardWriteArgs{Board: b.ID, Roles: &roles, Moves: &moves}
	_, err := boardWriteCommand(a, t.Context(), agentCmd(write), write)
	require.NoError(t, err)

	trial := boardArgs{Board: b.ID}
	reply, err := trialCommand(a, t.Context(), agentCmd(trial), trial)
	require.NoError(t, err)
	assert.Equal(t, trialReply{Items: []TrialItem{
		{Step: "dev", Problem: "no one fills the role Developer"},
		{Step: "qa", Problem: "the back move qa → analyst has no cap"},
	}}, reply)
}

func stepArgs(steps []Step) []stepArg {
	out := make([]stepArg, 0, len(steps))
	for _, s := range steps {
		in := stepArg{ID: s.ID, Title: s.Title, Role: s.Role, Column: s.Column, Kind: s.Kind, Code: s.Code}
		if s.Gate != nil {
			in.GateDecider, in.GateWhen, in.GateFinal = s.Gate.Decider, s.Gate.When, s.Gate.Final
			if s.Gate.Fallback != nil {
				in.GateAfter, in.GateTo = s.Gate.Fallback.After.String(), s.Gate.Fallback.To
			}
		}
		out = append(out, in)
	}
	return out
}
