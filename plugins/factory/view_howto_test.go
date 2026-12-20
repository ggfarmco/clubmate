package main

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func listItems(t *testing.T, tree sdui.Node, id string) []sdui.Item {
	t.Helper()
	items, ok := nodeByID(t, tree, id).Props["items"].([]sdui.Item)
	require.True(t, ok, "list %s", id)
	return items
}

func TestHowThisBoardWorksListsAssumptionsFirst(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	_, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, func(b *Board) error {
		b.Template = ""
		b.Source = map[string]Source{
			"analyst": {Kind: sourceWords, Words: "every idea is shaped first"},
			"step:qa": {Kind: sourceWords, Words: "tests must pass"},
		}
		return nil
	})
	require.NoError(t, err)
	id := howtoPage(b.ID, nil)

	steps := listItems(t, e.a.pageTree(t.Context(), testWS, id), id+"/steps")

	last := len(steps) - 2
	for _, s := range steps[:last] {
		assert.Equal(t, "my assumption", s.Caption)
	}
	assert.Equal(t, "from your words: every idea is shaped first", steps[last].Caption)
	assert.Equal(t, "from your words: tests must pass", steps[last+1].Caption)
}

func TestHowThisBoardWorksOfATemplateBoardHasNoAssumptionsAndNamesTheFinalDecider(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	id := howtoPage(b.ID, nil)
	tree := e.a.pageTree(t.Context(), testWS, id)

	for _, key := range []string{listSteps, listGates, listMoves} {
		for _, row := range listItems(t, tree, id+"/"+key) {
			assert.NotContains(t, row.Caption, "assumption", row.Label)
		}
	}
	gates := listItems(t, tree, id+"/"+listGates)
	final := gates[len(gates)-1]
	assert.Equal(t, "Requester gate", final.Label)
	assert.Contains(t, final.Caption, "decides: you")
	assert.Contains(t, final.Caption, "final gate")
}

func TestHowThisBoardWorksCutsAt50(t *testing.T) {
	e := newScreenEnv(t)
	board := developmentBoard()
	board.Steps, board.Moves = nil, nil
	for i := range 60 {
		board.Steps = append(board.Steps, Step{ID: fmt.Sprintf("s%d", i), Title: fmt.Sprintf("Step %d", i), Column: "progress"})
		if i > 0 {
			board.Moves = append(board.Moves, Move{From: fmt.Sprintf("s%d", i-1), To: fmt.Sprintf("s%d", i)})
		}
	}
	b, err := e.a.store.addBoard(t.Context(), testWS, board)
	require.NoError(t, err)
	id := howtoPage(b.ID, nil)

	cut := listItems(t, e.a.pageTree(t.Context(), testWS, id), id+"/steps")
	more := cut[len(cut)-1]

	assert.Len(t, cut, 51)
	assert.Equal(t, "Show earlier", more.Label)
	assert.Equal(t, "10 more", more.Detail)
	assert.Equal(t, pageActivity(howtoPage(b.ID, []string{"steps"})), more.Activity)
	full := e.a.pageTree(t.Context(), testWS, more.ID)
	assert.Len(t, listItems(t, full, more.ID+"/steps"), 60)
	assert.Len(t, listItems(t, full, more.ID+"/moves"), 51)
}

func TestHowThisBoardWorksShowsTheLiveChangeBeforeSwitchOn(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	e.card(b, "qa", "Fix the login", time.Now())
	_, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, func(b *Board) error {
		next := b.clone()
		next.Steps = append(next.Steps[:3:3], next.Steps[4:]...)
		b.Pending = &next
		return nil
	})
	require.NoError(t, err)
	id := howtoPage(b.ID, nil)

	tree := e.a.pageTree(t.Context(), testWS, id)

	text := treeJSON(t, tree)
	assert.Contains(t, text, "Step removed: QA")
	assert.Contains(t, text, "its step is gone: it asks you where to go")
	assert.Contains(t, text, "Switch the change on")
}

func TestPageActionsRefuseAnAgent(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	e.agent(agentWriteArgs{Name: "Ana", Roles: []string{"Analyst"}})
	cases := []struct {
		page, action string
		value        any
	}{
		{howtoPage(b.ID, nil), actionSwitchOn, nil},
		{howtoPage(b.ID, nil), actionChangeSend, map[string]string{howtoPage(b.ID, nil) + "/form/text": "change it"}},
		{pageIdea, actionAdd, map[string]string{pageIdea + "/form/text": "an idea"}},
	}
	for _, tc := range cases {
		raw, err := json.Marshal(tc.value)
		require.NoError(t, err)
		_, err = e.a.uiEvent(t.Context(), nil, pluginsdk.UIEvent{WorkspaceID: testWS, Slot: viewSlot(tc.page), Action: tc.action, Value: raw, Agent: true, Caller: "agt_7"})
		assert.Error(t, err, tc.action)
	}
	assert.Empty(t, e.fx.Delivered())
	assert.Empty(t, e.a.store.cards(testWS, ""))
	got, _ := e.a.store.board(testWS, b.ID)
	assert.True(t, got.Live)
}
