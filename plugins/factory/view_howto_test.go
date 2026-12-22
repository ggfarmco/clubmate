package main

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func listItems(t *testing.T, tree sdui.Node, id string) []sdui.Item {
	t.Helper()
	items, ok := nodeByID(t, tree, id).Props["items"].([]sdui.Item)
	require.True(t, ok, "list %s", id)
	return items
}

func routeNodes(t *testing.T, tree sdui.Node, id string) map[string]sdui.GraphNode {
	t.Helper()
	nodes, ok := nodeByID(t, tree, id+routeSuffix).Props["nodes"].([]sdui.GraphNode)
	require.True(t, ok)
	byID := map[string]sdui.GraphNode{}
	for _, n := range nodes {
		byID[n.ID] = n
	}
	return byID
}

func TestHowThisBoardWorksDrawsTheRoute(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	id := howtoPage(b.ID)

	nodes := routeNodes(t, e.a.pageTreeFor(t.Context(), testWS, id, true), id)

	assert.NotContains(t, nodes, "done")
	assert.True(t, nodes["analyst"].Start)
	assert.False(t, nodes["dev"].Start)
	assert.Equal(t, []sdui.GraphOut{
		{ID: "dev", Label: "↩ Developer · cap 3", State: sdui.EdgeNever},
		{ID: "analyst", Label: "↩ Analyst · cap 2", State: sdui.EdgeNever},
	}, nodes["qa"].Outs[1:])
	merge := nodes["merge"]
	assert.Equal(t, []string{sdui.KindCheck, "gate · nobody approves", "you"}, []string{merge.Kind, merge.KindLabel, merge.Detail})
	assert.Equal(t, []sdui.GraphOut{{ID: outDone, Label: "done", State: sdui.EdgePlain, End: true}}, merge.Outs)
	assert.Equal(t, "gate · Fable after 1 hour", nodes["architect"].KindLabel)
	assert.Equal(t, "nobody yet", nodes["analyst"].Detail)
	for _, n := range nodes {
		assert.False(t, n.Pending, n.ID)
	}
}

func TestHowThisBoardWorksMarksAssumptionsAndNumbersRepeatedSteps(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	_, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, func(b *Board) error {
		b.Template = ""
		b.Steps[3].Title = "Developer"
		b.Source = map[string]Source{"analyst": {Kind: sourceWords, Words: "every idea is shaped first"}}
		return nil
	})
	require.NoError(t, err)
	id := howtoPage(b.ID)

	tree := e.a.pageTreeFor(t.Context(), testWS, id, true)
	nodes := routeNodes(t, tree, id)

	assert.False(t, nodes["analyst"].Pending)
	assert.Contains(t, nodes["analyst"].Tooltip, "from your words: every idea is shaped first")
	assert.True(t, nodes["qa"].Pending)
	assert.Contains(t, nodes["qa"].Tooltip, "my assumption")
	assert.Equal(t, []string{"Developer 1", "Developer 2"}, []string{nodes["dev"].Label, nodes["qa"].Label})
	assert.Contains(t, treeJSON(t, tree), assumedHint)
}

func TestClickOnARouteStepOpensTheFillFormOfItsRole(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()

	_, err := e.event(howtoPage(b.ID), actionOpen, "dev")

	require.NoError(t, err)
	team := kindTeam + ":" + b.ID
	assert.Equal(t, pageForm{Kind: formFill, Step: "developer"}, e.a.form(testWS, team))
	e.ui.mu.Lock()
	defer e.ui.mu.Unlock()
	assert.Equal(t, viewSlot(team), e.ui.focused[len(e.ui.focused)-1])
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
	id := howtoPage(b.ID)

	tree := e.a.pageTree(t.Context(), testWS, id)

	text := treeJSON(t, tree)
	assert.Contains(t, text, `"label":"Step removed","detail":"QA"`)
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
		{howtoPage(b.ID), actionSwitchOn, nil},
		{howtoPage(b.ID), actionSwitchOff, nil},
		{howtoPage(b.ID), actionChangeSend, map[string]string{howtoPage(b.ID) + "/form/text": "change it"}},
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

func TestSwitchItOffMakesTheBoardOff(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	id := howtoPage(b.ID)
	assert.Contains(t, treeJSON(t, e.a.pageTree(t.Context(), testWS, id)), "Switch it off")

	_, err := e.a.uiEvent(t.Context(), nil, pluginsdk.UIEvent{WorkspaceID: testWS, Slot: viewSlot(id), Action: actionSwitchOff})
	require.NoError(t, err)

	got, _ := e.a.store.board(testWS, b.ID)
	assert.False(t, got.Live)
	text := treeJSON(t, e.a.pageTree(t.Context(), testWS, id))
	assert.Contains(t, text, "off · version 1 · no new step starts")
	assert.Contains(t, text, "Switch it on")
	assert.NotContains(t, text, "Switch it off")
}

func TestABigRouteShowsAsAListThatPassesTheCatalog(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	_, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, func(b *Board) error {
		from := "analyst"
		for i := range 20 {
			s := fmt.Sprintf("extra%d", i)
			b.Steps = append(b.Steps, Step{ID: s, Title: s, Role: "developer", Column: columnProgress, Kind: "feature"})
			b.Moves = append(b.Moves, Move{From: from, To: s})
			from = s
		}
		return nil
	})
	require.NoError(t, err)
	id := howtoPage(b.ID)

	page := e.a.pageTreeFor(t.Context(), testWS, id, true)

	require.NoError(t, internalsdui.Validate(page))
	lists := findNodes(page, func(n sdui.Node) bool { return n.ID == id+routeSuffix })
	require.Len(t, lists, 1)
	assert.Equal(t, "list", lists[0].Type)
	assert.Contains(t, treeJSON(t, page), "extra19")
}

func TestHowtoLiveBoardOffersNoCheckAndNoSwitchOnKey(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	id := howtoPage(b.ID)
	page := func() string {
		e.a.renderView(t.Context(), testWS, id)
		tree, _ := e.ui.tree(viewSlot(id))
		return treeJSON(t, tree)
	}

	live := page()
	assert.Contains(t, live, "C change · M merge settings · ⇧E export · ⇧Z full screen · Esc board")
	assert.NotContains(t, live, checkLabel)
	_, err := e.event(id, actionKey, "t")
	require.NoError(t, err)
	assert.Empty(t, e.a.form(testWS, id).Kind)

	_, err = e.a.store.mutateBoard(t.Context(), testWS, b.ID, func(b *Board) error {
		next := b.clone()
		b.Pending = &next
		return nil
	})
	require.NoError(t, err)
	changed := page()
	assert.Contains(t, changed, checkLabel)
	assert.Contains(t, changed, "T check the change · C change · M merge settings · ⇧E export · ⌘↩ switch it on")
}

func TestHowtoOnThePhoneIsARouteWithTheWayBack(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	id := howtoPage(b.ID)

	route := nodeByID(t, e.a.pageTree(t.Context(), testWS, id), id+routeSuffix)

	assert.Equal(t, "route", route.Type)
	assert.Contains(t, route.Props["steps"], sdui.RouteStep{ID: "qa", Label: "QA", Note: "nobody yet", State: sdui.StepAhead, Back: "↩ back to Developer, cap 3 · ↩ back to Analyst, cap 2"})
}
