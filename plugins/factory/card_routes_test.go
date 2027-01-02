package main

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"

	"github.com/stretchr/testify/require"
)

func TestCardRoutes(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c, r := e.a.waitAtGate(t, b)
	need, ok := e.a.needOf(testWS, b, c)
	require.True(t, ok)
	require.Equal(t, r.ID, need.Waits)
	require.Equal(t, c.ID, need.ID)
	require.Contains(t, need.Page, "card:")
	other, _ := e.a.waitAtGate(t, b)
	read := func(route string, p sdui.Params) sdui.Screen {
		sc, err := e.a.cardScreen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: route, Params: p})
		require.NoError(t, err)
		raw, err := sdui.CompileScreen(sc, sdui.AnyRoute, nil)
		require.NoError(t, err, route)
		_, err = sdui.ReadLive(raw)
		require.NoError(t, err, route)
		return sc
	}
	left, right := sdui.Params{"card": c.ID}, sdui.Params{"card": other.ID}
	read(screenCard, left)
	read(screenCard, right)
	read(screenNeeds, nil)
	for _, view := range []string{kindDetails, kindTimeline, kindSteps, kindText} {
		read(screenCard, sdui.Params{"card": c.ID, "view": view})
	}
	gate := sdui.Params{"card": c.ID, "request": r.ID}
	press := func(sc sdui.Screen, touch bool) pluginsdk.UIEvent {
		i := 0
		if touch {
			i = 1
		}
		buttons := findNodes(sc.Tree.Children[i], func(n sdui.Node) bool { return n.Props["action"] == actionApprove })
		require.NotEmpty(t, buttons)
		var seen string
		if !touch {
			seen = buttons[0].On[sdui.OnTap].Value.(map[string]any)["seen"].(string)
		}
		return pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: testWS, Route: screenCard, Params: left, NodeID: buttons[0].ID, Action: actionApprove, Seen: seen, Value: json.RawMessage("null")}
	}
	read(screenGate, gate)
	old := press(read(screenCard, left), false)
	e.followWithFinalGate(b)
	_, err := e.a.cardPress(t.Context(), old)
	require.Error(t, err)
	sc := read(screenCard, left)
	events := []pluginsdk.UIEvent{press(sc, false), press(sc, true)}
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range events {
		wg.Go(func() { _, errs[i] = e.a.cardPress(t.Context(), events[i]) })
	}
	wg.Wait()
	require.True(t, errs[0] == nil || errs[1] == nil, "%v", errs)
	count := 0
	for _, x := range e.a.tl.list(testWS, c.ID, 0, 50) {
		if x.Kind == entryVerdict {
			count++
		}
	}
	require.Equal(t, 1, count)
	now, _ := e.a.store.card(testWS, c.ID)
	require.Equal(t, "merge", now.Step)
	link := read(screenGate, gate)
	require.NotEmpty(t, findNodes(link.Tree, func(n sdui.Node) bool { return n.Props["text"] == now.Title }), "a link to an answered gate opens the card")
	still, ok := e.a.store.openGateOf(testWS, other)
	require.True(t, ok)
	require.Equal(t, other.ID, still.Card)
}

func TestWorkflowApplyCarriesBothEndsAndRejectsStaleSettings(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	for _, f := range []pageForm{newMergeForm(b), newBranchesForm(b)} {
		f.Merge.Now.Ends = endsPR
		button := applySettings(sdui.Button("apply", "Apply", ""), b, f)
		action := button.On[sdui.OnTap]
		raw, err := json.Marshal(action.Value)
		require.NoError(t, err)
		ev := pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: testWS, Route: screenWorkflow, Params: sdui.Params{paramBoard: b.ID}, Value: raw, Seen: action.Value.(map[string]any)["seen"].(string)}
		got, err := submittedSettings(ev, b, f.Kind)
		require.NoError(t, err)
		require.Equal(t, f, got)
		changed := b
		changed.Base = "other"
		changed.Ends = endsPR
		if b.Ends == endsPR {
			changed.Ends = endsLand
		}
		_, err = submittedSettings(ev, changed, f.Kind)
		require.Error(t, err)
	}
}

func TestCachedDecisionRows(t *testing.T) {
	a := app{visit: &cardVisit{}}
	var rows []decidedRow
	for i := range mostDecisions + 1 {
		rows = append(rows, decidedRow{ID: fmt.Sprint(i), Words: "Choice", Why: fmt.Sprint("Reason ", i), Entry: "shared"})
	}
	for _, mac := range []bool{true, false} {
		v := cardBlocks{at: stopDecided + "0"}
		a.decisionNodes(&v, "card", rows, nil, mac)
		tree := sdui.VStack(v.decisions[0], sdui.Form("post", sdui.TextField("comment", "", "Post to thread")))
		if mac {
			tree = sdui.WithAction(sdui.Keys("keys", []string{"return"}, tree), actionKey)
		}
		raw, err := sdui.CompileScreen(sdui.Screen{Tree: tree, State: a.visit.state}, sdui.AnyRoute, nil)
		require.NoError(t, err)
		live, err := sdui.ReadLive(raw)
		require.NoError(t, err)
		raw = live.Show(live.Tree, nil).JSON()
		require.Contains(t, string(raw), fmt.Sprint("Reason ", mostDecisions))
		require.Equal(t, sdui.ScopeKept, a.visit.state[decisionOpen].Scope)
		require.Equal(t, sdui.ScopeKept, a.visit.state[allDecisions].Scope)
	}
}
