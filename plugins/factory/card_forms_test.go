package main

import (
	"encoding/json"
	"strings"
	"testing"

	coreui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"

	"github.com/stretchr/testify/require"
)

func readCardForm(t *testing.T, a *app, route string, p sdui.Params) sdui.Screen {
	t.Helper()
	sc, err := a.cardScreen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: route, Params: p})
	require.NoError(t, err)
	raw, err := sdui.CompileScreen(sc, sdui.AnyRoute, nil)
	require.NoError(t, err)
	live, err := sdui.ReadLive(raw)
	require.NoError(t, err)
	for _, n := range findNodes(sc.Tree, func(n sdui.Node) bool { return n.Props["action"] == actionDiscuss }) {
		_, ok := live.Tree.Action(n.ID, actionDiscuss)
		require.True(t, ok, n.ID)
		require.Contains(t, cardEvents, actionDiscuss)
	}
	return sc
}

func formParams(id, card, request, kind string) sdui.Params {
	v := cardVisit{Forms: map[string]pageForm{id: {Kind: kind}}}
	p := sdui.Params{paramCard: card, paramForm: v.encoded()}
	if request != "" {
		p["request"] = request
	}
	return p
}

func savePress(t *testing.T, sc sdui.Screen, p sdui.Params, action string, fields map[string]any) []pluginsdk.UIEvent {
	t.Helper()
	var out []pluginsdk.UIEvent
	for i, layout := range sc.Tree.Children {
		nodes := findNodes(layout, func(n sdui.Node) bool { return n.Props["action"] == action })
		require.Len(t, nodes, 2)
		seen := nodes[0].On[sdui.OnSubmit].Value.(map[string]any)["seen"].(string)
		require.NotEmpty(t, seen)
		require.Equal(t, seen, nodes[1].On[sdui.OnTap].Value.(map[string]any)["seen"])
		values := map[string]any{}
		for k, v := range fields {
			if i == 1 {
				k = touchPrefix + k
			}
			values[k] = v
		}
		raw, err := json.Marshal(values)
		require.NoError(t, err)
		out = append(out, pluginsdk.UIEvent{By: testutil.Owner, Route: screenCard, WorkspaceID: testWS, Params: p, Action: action, NodeID: nodes[1].ID, Seen: seen, Value: raw})
	}
	return out
}

func TestCardRoutesEditAndWaitSaves(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c, _ := e.a.waitAtGate(t, b)
	id := cardPage(c.ID)
	p := formParams(id, c.ID, "", formEdit)
	sc := readCardForm(t, e.a, screenCard, p)
	save := func(text string, layout int) pluginsdk.UIEvent {
		return savePress(t, sc, p, actionSave, map[string]any{id + "/form/text": text, id + "/form/title": c.Title})[layout]
	}
	mac, pad := save("first", 0), save("stale", 1)
	_, err := e.a.cardPress(t.Context(), mac)
	require.NoError(t, err)
	res, err := e.a.cardPress(t.Context(), pad)
	require.ErrorIs(t, err, errFormChanged)
	require.Nil(t, res.Nav)
	old := cardSetArgs{Card: c.ID, Seen: pad.Seen, Text: new("stale")}
	_, err = cardSetCommand(e.a, t.Context(), userCmd(old), old)
	require.ErrorIs(t, err, errFormChanged)
	require.Equal(t, "first", e.get(c.ID).Text)
	sc = readCardForm(t, e.a, screenCard, p)
	_, err = e.a.cardPress(t.Context(), save("second", 1))
	require.NoError(t, err)
	require.Equal(t, "second", e.get(c.ID).Text)

	add := func() Card {
		on, _ := e.a.waitAtGate(t, b)
		_, err := e.waitOn("", cardWaitArgs{Card: c.ID, On: []string{on.ID}})
		require.NoError(t, err)
		return on
	}
	first := add()
	p = formParams(id, c.ID, "", formWaits)
	waits := func(keep ...string) pluginsdk.UIEvent {
		return savePress(t, readCardForm(t, e.a, screenCard, p), p, actionWaitSave, map[string]any{id + waitsSuffix: keep})[0]
	}
	stale := waits([]string{}...)
	second := add()
	_, err = e.a.cardPress(t.Context(), stale)
	require.ErrorIs(t, err, errFormChanged)
	_, err = e.waitOn("", cardWaitArgs{Card: c.ID, On: []string{first.ID}, Remove: true, Seen: stale.Seen})
	require.ErrorIs(t, err, errFormChanged)
	require.Len(t, e.get(c.ID).openWaits(), 2)
	_, err = e.a.cardPress(t.Context(), waits(second.ID))
	require.NoError(t, err)
	remaining := e.get(c.ID).openWaits()
	require.Len(t, remaining, 1)
	require.Equal(t, second.ID, remaining[0].Card)
}

func TestCardRoutesLongNoteAndLocalPick(t *testing.T) {
	e := newTalkEnv(t)
	note := strings.Repeat("я", 2000)
	require.NoError(t, e.note(note, "analyst"))
	id := gatePage(e.b.ID, e.c.Step, e.c.ID)
	ev := pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: testWS, Route: screenGate, Params: sdui.Params{paramCard: e.c.ID, "request": e.r.ID}, NodeID: id + "/backOpen", Action: actionBackOpen, Value: json.RawMessage(`{"open":true}`)}
	res, err := e.a.cardPress(t.Context(), ev)
	require.NoError(t, err)
	require.NotNil(t, res.Nav)
	require.NotNil(t, res.Nav.Replace)
	p := res.Nav.Replace.Params
	def := coreui.ScreenDef{ID: screenGate, Params: []string{paramCard, "request", paramForm}}
	require.NoError(t, def.CheckParams(p))
	require.NotContains(t, p[paramForm], "я")
	sc := readCardForm(t, e.a, screenGate, p)
	raw, err := sdui.CompileScreen(sc, sdui.AnyRoute, nil)
	require.NoError(t, err)
	live, err := sdui.ReadLive(raw)
	require.NoError(t, err)
	touch := sdui.ForEnv(live.Tree, sdui.Env{Idiom: "phone", Input: "touch", Width: "compact"}, nil)
	decisions := findNodes(sc.Tree.Children[1], func(n sdui.Node) bool { return n.Type == "decision" })
	require.Len(t, decisions, 1)
	for _, key := range []string{"open", "cancel"} {
		link := decisions[0].Props[key].(sdui.DecisionLink)
		_, ok := touch.Action(link.ID, link.Action)
		require.True(t, ok, link.ID)
		ev.Params, ev.NodeID, ev.Action, ev.Value = p, link.ID, link.Action, nil
		result, err := e.a.cardPress(t.Context(), ev)
		require.NoError(t, err)
		require.NotNil(t, result.Nav)
	}
	for _, layout := range sc.Tree.Children {
		notes := findNodes(layout, func(n sdui.Node) bool { return strings.HasSuffix(n.ID, notesNode) })
		require.NotEmpty(t, notes)
		require.Equal(t, note, notes[0].Props["value"])
		picks := findNodes(layout, func(n sdui.Node) bool { return strings.Contains(n.ID, stepsNode+"/") })
		require.NotEmpty(t, picks)
		for _, pick := range picks {
			require.Empty(t, pick.Props["action"])
			require.Empty(t, pick.On)
		}
	}
	require.NoError(t, e.note("updated", "analyst"))
	sc = readCardForm(t, e.a, screenGate, p)
	for _, n := range findNodes(sc.Tree, func(n sdui.Node) bool { return strings.HasSuffix(n.ID, notesNode) }) {
		require.Empty(t, n.Props["value"])
	}
}

func TestCardRoutesDiscussLocalAgent(t *testing.T) {
	for _, route := range []string{screenCard, screenGate} {
		t.Run(route, func(t *testing.T) {
			e := newScreenEnv(t)
			b := e.board()
			c, r := e.a.waitAtGate(t, b)
			id, request := cardPage(c.ID), ""
			if route == screenGate {
				id, request = gatePage(b.ID, c.Step, c.ID), r.ID
			}
			p := formParams(id, c.ID, request, formDiscuss)
			sc := readCardForm(t, e.a, route, p)
			mac := sc.Tree.Children[0]
			require.Empty(t, findNodes(mac, func(n sdui.Node) bool { return n.Props["action"] == "agentDraft" }))
			buttons := findNodes(mac, func(n sdui.Node) bool { return n.Type == "button" && n.Props["action"] == actionDiscuss })
			require.Len(t, buttons, 1)
			fields := buttons[0].On[sdui.OnTap].Value.(map[string]any)
			for k, v := range map[string]string{"agent": "codex", "model.codex": "model-a", "effort.codex": "high", id + aboutNode: "Keep my words"} {
				require.NotEmpty(t, findNodes(mac, func(n sdui.Node) bool { return n.ID == k }), k)
				fields[k] = v
			}
			raw, err := json.Marshal(fields)
			require.NoError(t, err)
			_, err = e.a.cardPress(t.Context(), pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: testWS, Route: route, Params: p, Action: actionDiscuss, NodeID: buttons[0].ID, Value: raw})
			require.NoError(t, err)
			runs := e.fx.Started()
			require.Len(t, runs, 1)
			require.Equal(t, "codex", runs[0].Runtime)
			require.Equal(t, "model-a", runs[0].Model)
			require.Equal(t, "high", runs[0].Effort)
			require.Contains(t, runs[0].Prompt, "Keep my words")
		})
	}
}

func TestCardRoutesEarlierStepsStayLocal(t *testing.T) {
	list := agentsapi.ReturnList{ID: "back/steps", Places: []agentsapi.DecisionStep{{ID: "dev", Title: "Dev"}, {ID: "qa", Title: "QA"}}}
	for _, name := range []string{"one", "two", "three", "four", "five", "six"} {
		list.Earlier = append(list.Earlier, agentsapi.DecisionStep{ID: name, Title: name})
	}
	rows := backRows(list, "qa", "QA gets votes", true)
	screen := sdui.Screen{Tree: sdui.Form("back", append(rows, sdui.TextField("why", "", "Reason"))...), State: map[string]sdui.StateDef{backLevel: {Type: "number", Default: 0}}}
	_, err := sdui.CompileScreen(screen, sdui.AnyRoute, nil)
	require.NoError(t, err)
	more := findNodes(screen.Tree, func(n sdui.Node) bool { return n.Type == "button" })
	require.Len(t, more, 2)
	for i, n := range more {
		act := n.On[sdui.OnTap]
		require.Equal(t, sdui.DoSet, act.Do)
		require.Equal(t, backLevel, act.State)
		require.Equal(t, i+1, act.Value)
	}
	choices := findNodes(screen.Tree, func(n sdui.Node) bool { return n.Type == "choice" })
	require.Len(t, choices, 3)
	for _, n := range choices {
		require.Empty(t, n.Props["action"])
		require.Empty(t, n.On)
	}
	require.Len(t, choices[2].Props["options"], 8)
}

func TestCardRoutesMoveKeepsReason(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c, _ := e.a.waitAtGate(t, b)
	id := cardPage(c.ID)
	p := formParams(id, c.ID, "", formMove)
	sc := readCardForm(t, e.a, screenCard, p)
	for _, layout := range sc.Tree.Children {
		lists := findNodes(layout, func(n sdui.Node) bool { return strings.HasSuffix(n.ID, "/form/steps") })
		require.Len(t, lists, 1)
		require.Equal(t, sdui.DoSet, lists[0].On[sdui.OnSelect].Do)
		require.Equal(t, moveStep, lists[0].On[sdui.OnSelect].State)
	}
	raw, err := json.Marshal(map[string]string{id + "/form/why": "Check question"})
	require.NoError(t, err)
	_, err = e.a.cardPress(t.Context(), pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: testWS, Route: screenCard, Params: p, Action: actionMove, NodeID: id + "/form/move", State: json.RawMessage(`{"moveStep":"analyst"}`), Value: raw})
	require.NoError(t, err)
	require.Equal(t, "analyst", e.get(c.ID).Step)
	entries, err := json.Marshal(e.a.tl.list(testWS, c.ID, 0, 50))
	require.NoError(t, err)
	require.Contains(t, string(entries), "Check question")
}

func TestAGateWhoseResultHasScreenshotsTakesTheAnswer(t *testing.T) {
	e := newScreenEnv(t)
	b, err := e.a.store.mutateBoard(t.Context(), testWS, e.board().ID, Editor{By: userLocal}, func(b *Board) error {
		for _, s := range b.Steps {
			if isFinal(s) {
				s.Gate.Decider = userLocal
			}
		}
		return nil
	})
	require.NoError(t, err)
	c := e.a.testCard(t, b, "security", stateWorking)
	c, _, err = e.a.advance(t.Context(), testWS, c.ID, "merge", devAgent, "")
	require.NoError(t, err)
	_, err = e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error { c.ResultRun = "fs_dev"; return nil })
	require.NoError(t, err)
	r, ok := e.a.openGateOf(testWS, c)
	require.True(t, ok)
	after := sdui.ImageRef{Path: "/r/after.png", Rel: "after.png"}
	result := sdui.VStack(sdui.Text("Done"), sdui.Shots("agt_dev/result-1/shots", "agt_dev", []sdui.Shot{{After: after}, {Label: "List", Before: &after, After: after}}))
	e.fx.ResultPage = &result
	params := sdui.Params{paramCard: c.ID, "request": r.ID}
	sc := readCardForm(t, e.a, screenGate, params)
	require.Len(t, findNodes(sc.Tree.Children[1], func(n sdui.Node) bool { return n.Type == "shots" }), 1)
	approve := findNodes(sc.Tree.Children[1], func(n sdui.Node) bool { return n.Props["action"] == actionApprove })
	require.Len(t, approve, 1)
	_, err = e.a.cardPress(t.Context(), pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: testWS, Route: screenGate, Params: params, NodeID: approve[0].ID, Action: actionApprove})
	require.NoError(t, err)
	_, open := e.a.openGateOf(testWS, e.get(c.ID))
	require.False(t, open)
}
