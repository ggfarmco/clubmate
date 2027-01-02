package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func TestFormOfOneViewerStaysThere(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	_, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, Editor{By: userLocal}, func(b *Board) error { b.Ends = endsPR; return nil })
	require.NoError(t, err)
	c, r := e.a.waitAtGate(t, b)
	e.followWithFinalGate(b)
	card := cardPage(c.ID)
	p := sdui.Params{paramCard: c.ID}
	page := func(params sdui.Params) string {
		sc, err := e.a.cardScreen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: screenCard, Params: params})
		require.NoError(t, err)
		return mustJSON(t, sc.Tree)
	}
	initial := page(p)
	res, err := e.a.cardPress(t.Context(), pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: testWS, Route: screenCard, Params: p, NodeID: touchPrefix + card + "/move", Action: actionMoveOpen})
	require.NoError(t, err)
	require.NotNil(t, res.Nav)
	assert.Contains(t, page(res.Nav.Replace.Params), card+"/form")
	assert.Equal(t, initial, page(p))
	require.NoError(t, e.a.answerGate(t, gateAnswerArgs{Card: c.ID, Request: r.ID, Verdict: verdictApprove}))
	moved, _ := e.a.store.card(testWS, c.ID)
	last, ok := e.a.store.waitingGate(testWS, moved)
	require.True(t, ok)
	gate := sdui.Params{paramCard: c.ID, "request": last.ID}
	sc, err := e.a.cardScreen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: screenGate, Params: gate})
	require.NoError(t, err)
	_, err = e.a.store.mutateBoard(t.Context(), testWS, b.ID, Editor{By: userLocal}, func(b *Board) error { b.Ends = endsLand; return nil })
	require.NoError(t, err)
	_, err = e.a.cardPress(t.Context(), pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: testWS, Route: screenGate, Params: gate, NodeID: sc.Tree.Children[0].ID, Action: actionKey, Value: json.RawMessage(`"a"`)})
	require.ErrorIs(t, err, errGateChanged)
}
func TestDraftOfAPhoneSurvivesALostConnection(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	p := sdui.Params{paramBoard: b.ID, paramForm: formMerge}
	press := func(params sdui.Params, act, value string) sdui.Params {
		raw, _ := json.Marshal(value)
		result, err := e.a.roomPress(t.Context(), pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: testWS, Route: screenWorkflow, Params: params, NodeID: touchPrefix + howtoPage(b.ID), Action: act, Value: raw})
		require.NoError(t, err)
		require.NotNil(t, result.Nav)
		target := result.Nav.Replace
		if target == nil {
			target = result.Nav.Push
		}
		require.NotNil(t, target)
		return target.Params
	}
	picked := press(p, actionChoose, choiceEndsPrefix+endsPR)
	draft := readRoom(t, e.a, screenWorkflow, picked)
	assert.NotEqual(t, mustJSON(t, draft), mustJSON(t, readRoom(t, e.a, screenWorkflow, p)))
	assert.Equal(t, mustJSON(t, draft), mustJSON(t, readRoom(t, e.a, screenWorkflow, picked)))
	rule := press(picked, actionChoose, choiceAddRule)
	require.Equal(t, formRule, rule[paramForm])
	back := press(rule, actionCloseForm, "")
	scene, err := e.a.room(t.Context(), testWS, screenWorkflow, back, "")
	require.NoError(t, err)
	require.Equal(t, endsPR, scene.form(testWS, scene.id).Merge.Now.Ends)
}
