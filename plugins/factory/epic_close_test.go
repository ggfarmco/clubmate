package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/backlogapi"
)

func (e *pullEnv) setWontDo(card string, wontDo bool, closes ...string) error {
	args := cardSetArgs{Card: card, WontDo: &wontDo, Closes: closes}
	_, err := cardSetCommand(e.a, e.t.Context(), userCmd(args), args)
	return err
}

func (e *pullEnv) states(cards ...Card) []string {
	out := make([]string, len(cards))
	for i, c := range cards {
		out[i] = e.get(c.ID).State
	}
	return out
}

func TestAnEpicClosesOnlyWithTheCardsThatWereShownAndComesBackWithThem(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	epic := e.epic(b, landsBranch, line("a"), line("b"), line("c"), line("d", "c"), acceptLine)
	cards := e.made(epic, 5)
	done, left, one, two, last := cards[0], cards[1], cards[2], cards[3], cards[4]
	e.end(done, stateDone)
	require.NoError(t, e.setWontDo(left.ID, true))
	assert.Equal(t, stateEpic, e.get(epic.ID).State, "Won't do of an ordinary card leaves the epic open")
	e.agent(agentWriteArgs{Name: "Ann", Roles: []string{"Analyst"}})
	e.a.poke(testWS)
	run := e.starts(1)[0].Run
	testutil.Eventually(t, func() bool { cl, _ := e.a.store.claim(testWS, one.ID); return cl.Started }, waitFor)

	// The press sends the list of the sheet, and another device adds a card in between.
	sheet, s := e.drawn(nil, func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
		r.Params[paramForm] = formEndEpic
		return e.a.epicFormScreen(ctx, r)
	}, screenEpicForm, epic.ID)
	assert.Contains(t, sheet, "these 3 open cards")
	stop := findNodes(s.Tree, func(n sdui.Node) bool { return n.On[sdui.OnTap].Action == actionWontDo })
	require.Len(t, stop, 1)
	shown, err := json.Marshal(stop[0].On[sdui.OnTap].Value)
	require.NoError(t, err)
	press := func() error {
		_, err := e.a.onEpicForm(t.Context(), pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: testWS, Route: screenEpicForm, Params: sdui.Params{paramCard: epic.ID}, Action: actionWontDo, Value: shown})
		return err
	}
	late, _, err := addTo(e.a, t, userCmd(nil), cardAddArgs{Board: b.ID, Title: "Late", Epic: epic.ID})
	require.NoError(t, err)
	open := []Card{one, two, last, late}
	was := e.states(append(open, epic)...)
	require.ErrorIs(t, press(), errEpicChanged)
	for _, id := range []string{epic.ID, last.ID} {
		err := e.setWontDo(id, true)
		for _, c := range open {
			require.ErrorContains(t, err, "#"+cardNo(c))
		}
	}
	assert.Equal(t, was, e.states(append(open, epic)...))

	// The storage fails in the middle, and the work goes on after a restart.
	e.fail("card/" + testWS + "/" + two.ID)
	require.NoError(t, e.setWontDo(last.ID, true, idsOf(open)...))
	assert.Equal(t, stateEpic, e.get(epic.ID).State)
	assert.Equal(t, stateWontDo, e.get(last.ID).State)
	assert.NotEqual(t, stateWontDo, e.get(two.ID).State)
	e.restart()
	e.fail("")
	e.a.poke(testWS)
	e.becomes(epic, stateWontDo)
	e.stops(run)
	assert.Equal(t, []string{stateDone, stateWontDo, stateWontDo, stateWontDo, stateWontDo, stateWontDo}, e.states(done, left, one, two, last, late))
	branch := e.get(epic.ID).Epic.Branch
	testutil.Eventually(t, func() bool { return !e.get(epic.ID).Epic.BranchReady }, waitFor)

	require.NoError(t, e.setWontDo(epic.ID, false))
	testutil.Eventually(t, func() bool { return e.get(epic.ID).Epic.BranchReady }, waitFor)
	assert.Equal(t, []string{stateEpic, stateDone, stateWontDo, stateWaitsForCard, stateWaitsForCard}, e.states(epic, done, left, two, last))
	assert.Equal(t, branch, e.get(epic.ID).Epic.Branch)
	assert.Len(t, e.a.store.openMembers(testWS, epic.ID), 4)
	assert.Len(t, e.get(last.ID).holding(b), 3)
}

func TestTheEndOfTheTaskOfAnEpicIsHandledOnce(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	epic := e.epic(b, landsEach, line("a"))
	_, err := e.a.store.mutateCard(t.Context(), testWS, epic.ID, func(c *Card) error { c.Backlog = 7; return nil })
	require.NoError(t, err)
	card := e.made(epic, 1)[0]
	e.a.poke(testWS)
	end := backlogapi.End{Card: epic.ID, Why: backlogapi.WhyWontDo, At: time.Now()}
	command := func() {
		t.Helper()
		_, err := cardEndCommand(e.a, t.Context(), pluginsdk.CommandRun{WorkspaceID: testWS, Via: viaBacklog}, end)
		require.NoError(t, err)
	}
	sync := func() {
		t.Helper()
		require.NoError(t, e.a.endCard(t.Context(), testWS, end.Card, Ended{Why: end.Why, By: userLocal, At: end.At, Backlog: true}, endMarks[end.Why], nil))
	}
	said := func() int {
		n := 0
		require.NoError(t, e.a.tl.load(t.Context(), testWS, epic.ID))
		for _, p := range e.a.tl.list(testWS, epic.ID, 0, e.a.tl.count(testWS, epic.ID)) {
			if p.Text == postTaskClosed {
				n++
			}
		}
		return n
	}
	command()
	sync()
	assert.Equal(t, 1, said())
	e.end(card, stateDone)
	e.agent(agentWriteArgs{Name: "Ann", Roles: []string{"Analyst"}})
	e.a.poke(testWS)
	run, _ := e.checked(epic, 1)
	sync()
	e.restart()
	sync()
	command()
	assert.Equal(t, 1, said())
	assert.NotEqual(t, stateWontDo, e.get(epic.ID).State)
	cl, _ := e.a.store.claim(testWS, epic.ID)
	assert.Equal(t, run, cl.Run, "the check goes on")

	end.At = time.Now()
	command()
	e.becomes(epic, stateWontDo)
	e.stops(run)
	assert.Equal(t, stateDone, e.get(card.ID).State)
}
