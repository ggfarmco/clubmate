package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func gapOf(card, key string) stepDoneArgs {
	l := line(key)
	l.Why = "The request asks for " + key + "."
	return stepDoneArgs{Card: card, Notes: "It lacks " + key + ".", Cards: &[]CutCard{l}}
}

// checked waits for the n-th check of the epic and gives its run and its prompt.
func (e *pullEnv) checked(epic Card, n int) (run, prompt string) {
	e.t.Helper()
	testutil.Eventually(e.t, func() bool {
		var prompts []string
		for _, s := range e.fx.Started() {
			if s.Card == epic.ID {
				prompts = append(prompts, s.Prompt)
			}
		}
		for _, d := range e.fx.Delivered() {
			if d.Card == epic.ID {
				prompts = append(prompts, d.Text)
			}
		}
		cl, held := e.a.store.claim(testWS, epic.ID)
		if len(prompts) < n || !held || !cl.Started {
			return false
		}
		require.Len(e.t, prompts, n)
		run, prompt = cl.Run, prompts[n-1]
		return true
	}, waitFor)
	return run, prompt
}

func TestTheAnalystChecksAnEpicAtItsEnd(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	epic := e.epic(b, landsEach, line("a"), line("b", "a"))
	cards := e.made(epic, 2)
	outside := e.card(b, "qa", "Outside", time.Now())
	_, err := e.waitOn("", cardWaitArgs{Card: outside.ID, On: []string{"1"}, Step: "qa"})
	require.NoError(t, err)
	e.end(cards[0], stateDone)
	e.end(cards[1], stateWontDo)
	e.becomes(epic, stateQueued)
	e.agent(agentWriteArgs{Name: "Ann", Roles: []string{"Analyst"}})
	e.a.poke(testWS)
	run, prompt := e.checked(epic, 1)
	assert.Contains(t, prompt, "landed in feat/x as 000000002")
	assert.NotContains(t, prompt, "Next steps you may pick")
	assert.NotContains(t, prompt, "next: ")

	e.restart()
	e.a.poke(testWS)
	testutil.Never(t, func() bool { return len(e.fx.Started()) > 1 }, quietTime)
	before := e.records()
	require.Error(t, e.stepDone(run, stepDoneArgs{Card: epic.ID, Next: "architect", Notes: "x"}))
	require.ErrorIs(t, e.stepDone(run, stepDoneArgs{Card: epic.ID, Close: "x", Notes: "x"}), errEndsEpic)
	require.ErrorIs(t, e.stepDone(run, stepDoneArgs{Card: epic.ID}), errCheckNotes)
	silent := gapOf(epic.ID, "c")
	(*silent.Cards)[0].Why = ""
	require.ErrorContains(t, e.stepDone(run, silent), "why is required")
	base := "main"
	write := cardWriteArgs{Card: epic.ID, Base: &base}
	cmd := agentCmd(write)
	cmd.Caller = "agt_" + run
	_, err = cardWriteCommand(e.a, t.Context(), cmd, write)
	require.ErrorIs(t, err, errCheckBase)
	assert.Equal(t, before, e.records())

	for n := range 2 {
		require.NoError(t, e.stepDone(run, gapOf(epic.ID, "c")))
		made := e.made(epic, 3+n)[2+n]
		assert.Equal(t, "The request asks for c.", made.InEpic.Why)
		assert.Equal(t, stateEpic, e.get(epic.ID).State)
		e.end(made, stateDone)
		run, _ = e.checked(epic, 2+n)
	}
	third := func() {
		t.Helper()
		require.NoError(t, e.stepDone(run, gapOf(epic.ID, "c")))
		e.restart()
		needs := e.a.needList(testWS)
		require.Len(t, needs, 1)
		assert.Equal(t, "Add 1 card to epic #1?", needs[0].Question)
	}
	third()
	assert.Len(t, e.a.store.membersOf(testWS, epic.ID), 4)
	require.ErrorIs(t, e.answerCut(epic, verdictSendBack, "architect", ""), errEndAnswer)
	require.NoError(t, e.answerCut(epic, verdictRevise, "", "Look at the search again."))
	e.a.poke(testWS)
	run, prompt = e.checked(epic, 4)
	assert.Contains(t, prompt, "The user's words: Look at the search again.")
	third()
	require.NoError(t, e.answerCut(epic, verdictApprove, "", ""))
	e.end(e.made(epic, 5)[4], stateDone)
	run, prompt = e.checked(epic, 5)
	assert.NotContains(t, prompt, "The user wants a new check")
	third()

	member := e.a.store.membersOf(testWS, epic.ID)[0]
	e.end(member, stateBlocked)
	before = e.records()
	require.ErrorContains(t, e.answerCut(epic, verdictClose, "", ""), "card #2 of this epic is still open")
	assert.Equal(t, before, e.records())
	e.end(member, stateDone)
	require.NoError(t, e.answerCut(epic, verdictClose, "", ""))
	e.a.poke(testWS)
	done := e.get(epic.ID)
	assert.Equal(t, []string{stateDone, "done", "It lacks c."}, []string{done.State, done.Step, done.Epic.Result})
	testutil.Eventually(t, func() bool { return e.get(outside.ID).State != stateWaitsForCard }, waitFor)
}

// replaces switches on a board that has a new step in place of this one.
func (e *pullEnv) replaces(b Board, step string) []Impact {
	e.t.Helper()
	b, err := e.a.store.mutateBoard(e.t.Context(), testWS, b.ID, Editor{By: userLocal}, func(b *Board) error {
		next := b.clone()
		next.Pending = nil
		for i := range next.Steps {
			if next.Steps[i].ID == step {
				next.Steps[i].ID = step + "-2"
			}
		}
		for i, m := range next.Moves {
			if m.From == step {
				next.Moves[i].From = step + "-2"
			}
			if m.To == step {
				next.Moves[i].To = step + "-2"
			}
		}
		b.Pending = &next
		return nil
	})
	require.NoError(e.t, err)
	_, changes, err := e.a.switchOn(e.t.Context(), testWS, b.ID, Editor{By: userLocal}, nil, "")
	require.NoError(e.t, err)
	return changes
}

func TestAnEpicGoesOnWhenTheBoardLosesItsStep(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	epic := e.epic(b, landsEach, line("a"))
	card := e.made(epic, 1)[0]
	for _, i := range e.replaces(b, "architect") {
		assert.NotEqual(t, epic.ID, i.Card)
	}
	testutil.Eventually(t, func() bool { return e.get(epic.ID).Step == "analyst" }, waitFor)
	assert.Equal(t, stateEpic, e.get(epic.ID).State)
	e.end(card, stateDone)
	e.agent(agentWriteArgs{Name: "Ann", Roles: []string{"Analyst"}})
	run, _ := e.checked(epic, 1)

	e.replaces(b, "analyst")
	e.stops(run)
	run, _ = e.checked(epic, 2)
	assert.Equal(t, "analyst-2", e.get(epic.ID).Step)

	_, err := e.a.store.mutateCard(t.Context(), testWS, epic.ID, func(c *Card) error { c.Epic.Checks = maxGaps - 1; return nil })
	require.NoError(t, err)
	require.NoError(t, e.stepDone(run, gapOf(epic.ID, "c")))
	require.Len(t, e.a.needList(testWS), 1)
	e.replaces(b, "analyst-2")
	run, _ = e.checked(epic, 3)
	assert.Empty(t, e.a.needList(testWS))
	require.NoError(t, e.stepDone(run, stepDoneArgs{Card: epic.ID, Notes: "It works."}))
	assert.Equal(t, stateDone, e.get(epic.ID).State)
}
