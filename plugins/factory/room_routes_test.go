package main

import (
	"encoding/json"
	"testing"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"github.com/stretchr/testify/require"
)

func readRoom(t *testing.T, a *app, route string, p sdui.Params) sdui.Screen {
	t.Helper()
	sc, err := a.roomScreen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: route, Params: p})
	require.NoError(t, err)
	raw, err := sdui.CompileScreen(sc, sdui.AnyRoute, nil)
	require.NoError(t, err, "%s %v", route, p)
	_, err = sdui.ReadLive(raw)
	require.NoError(t, err)
	return sc
}
func TestRoomScreens(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	ag := e.developer("Ada")
	for _, route := range []string{screenTeam, screenWorkflow, screenPeople, screenCouncil, screenServer, screenHowTo, screenLink, screenAgent} {
		t.Run(route, func(t *testing.T) {
			p := sdui.Params{paramBoard: b.ID}
			switch route {
			case screenAgent:
				p[paramAgent] = ag.ID
			case screenLink, screenHowTo:
				p = nil
			case screenPeople:
				p[paramForm] = formInvite
			}
			readRoom(t, e.a, route, p)
		})
	}
	for _, form := range []string{formRole, formFill, formNewAgent, formAdd, formTexts, formMerge, formBranches, formChange, formEdit, formMemory, formNote, formTakeover} {
		t.Run(form, func(t *testing.T) {
			p := sdui.Params{paramBoard: b.ID, paramForm: form}
			route := screenTeam
			switch form {
			case formMerge, formBranches, formChange:
				route = screenWorkflow
			case formEdit, formMemory, formNote, formTakeover:
				route = screenAgent
				p[paramAgent] = ag.ID
			case formAdd:
			default:
				p["role"] = b.Roles[0].ID
			}
			sc := readRoom(t, e.a, route, p)
			again := readRoom(t, e.a, route, p)
			x, _ := json.Marshal(sc)
			y, _ := json.Marshal(again)
			require.True(t, string(x) == string(y), "unstable route")
		})
	}
}
func roomAction(t *testing.T, a *app, route string, p sdui.Params, action, prefix string, fields map[string]any) pluginsdk.UIEvent {
	t.Helper()
	sc := readRoom(t, a, route, p)
	for _, n := range findNodes(sc.Tree, func(n sdui.Node) bool { return n.Type == "button" }) {
		act := n.On[sdui.OnTap]
		if act.Action != action || (prefix != "" && n.ID[:min(len(n.ID), len(prefix))] != prefix) {
			continue
		}
		for k, v := range act.Value.(map[string]any) {
			fields[k] = v
		}
		raw, err := json.Marshal(fields)
		require.NoError(t, err)
		return pluginsdk.UIEvent{WorkspaceID: testWS, Route: route, Params: p, Action: action, NodeID: n.ID, Seen: fields["seen"].(string), Value: raw}
	}
	t.Fatalf("no %s on %s", action, route)
	return pluginsdk.UIEvent{}
}
func TestRoomClients(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	ada, ben := e.developer("Ada"), e.developer("Ben")
	edit := func(ag Agent, prefix, text string) pluginsdk.UIEvent {
		id := prefix + agentPage(ag.ID, b.ID) + "/form/"
		fields := map[string]any{}
		for k, v := range map[string]string{"name": ag.Name, "roles": "Developer", "runtime": ag.Runtime, "model": "", "effort": "", "instructions": text, "steps": "", "cards": "1", "knowledge": ""} {
			fields[id+k] = v
		}
		return roomAction(t, e.a, screenAgent, sdui.Params{paramBoard: b.ID, paramAgent: ag.ID, paramForm: formEdit}, actionSave, prefix, fields)
	}
	left, right := edit(ada, "", "first draft"), edit(ben, touchPrefix, "second draft")
	for _, ev := range []pluginsdk.UIEvent{right, left} {
		_, err := e.a.roomPress(t.Context(), ev)
		require.NoError(t, err)
	}
	for k, want := range map[string]string{ada.ID: "first draft", ben.ID: "second draft"} {
		ag, _ := e.a.store.agent(testWS, k)
		require.Equal(t, want, ag.Instructions)
	}
	_, err := e.a.roomPress(t.Context(), left)
	require.ErrorIs(t, err, errRoomChanged)
	role := b.Roles[0]
	params := sdui.Params{paramBoard: b.ID, paramForm: formTexts, "role": role.ID}
	key := teamPage(b.ID) + "/form/" + role.ID + "/" + keyOfRole
	first := roomAction(t, e.a, screenTeam, params, actionTextsApply, "", map[string]any{key: "one"})
	second := roomAction(t, e.a, screenTeam, params, actionTextsApply, touchPrefix, map[string]any{touchPrefix + key: "unsent"})
	_, err = e.a.roomPress(t.Context(), first)
	require.NoError(t, err)
	result, err := e.a.roomPress(t.Context(), second)
	require.ErrorIs(t, err, errRoomChanged)
	require.Nil(t, result.Nav)
	require.Equal(t, "unsent", fieldsValue(second.Value)[touchPrefix+key])
	stored, _ := e.a.store.board(testWS, b.ID)
	require.Equal(t, "one", stored.Roles[0].Instructions)
}

func TestRoomAssignment(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	a := e.developer("First")
	other := e.developer("Second")
	p := sdui.Params{paramBoard: b.ID, paramForm: formFill, "role": "developer"}
	raw, _ := json.Marshal(a.address())
	chosen, err := e.a.roomPress(t.Context(), pluginsdk.UIEvent{WorkspaceID: testWS, Route: screenTeam, Params: p, Action: actionChoose, Value: raw})
	require.NoError(t, err)
	require.NotNil(t, chosen.Nav)
	selected := chosen.Nav.Replace.Params
	save := roomAction(t, e.a, screenTeam, selected, actionApply, "", map[string]any{})
	stale := roomAction(t, e.a, screenTeam, selected, actionApply, touchPrefix, map[string]any{})
	_, err = e.a.roomPress(t.Context(), save)
	require.NoError(t, err)
	got, _ := e.a.store.board(testWS, b.ID)
	r, ok := roleOf(got, "developer")
	require.True(t, ok)
	require.Equal(t, []Address{other.address()}, e.a.workers(testWS, r))
	_, err = e.a.roomPress(t.Context(), stale)
	require.ErrorIs(t, err, errRoomChanged)
}

func TestRoomReply(t *testing.T) {
	e := newScreenEnv(t)
	p := sdui.Params{"reply": "ticket"}
	readRoom(t, e.a, screenLink, p)
	e.a.teamReplies.Store(teamReplyKey{testWS, "ticket"}, teamReply{waiting: true})
	get := func(ws string) (sdui.Screen, error) {
		return e.a.teamReplyScreen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: ws, Params: p})
	}
	_, err := get("elsewhere")
	require.ErrorIs(t, err, pluginsdk.ErrGone)
	pending, err := get(testWS)
	require.NoError(t, err)
	require.Contains(t, mustJSON(t, pending), textAsking)
	e.a.teamReplies.Store(teamReplyKey{testWS, "ticket"}, teamReply{target: place{screenTeam, sdui.Params{paramBoard: "b"}}})
	ready, err := get(testWS)
	require.NoError(t, err)
	_, err = sdui.CompileScreen(ready, sdui.AnyRoute, nil)
	require.NoError(t, err)
	require.Equal(t, "b", ready.Tree.On[sdui.OnTap].Params[paramBoard])
}
func TestRoomCouncils(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	for _, kind := range []string{formExperts, formDecides} {
		for _, step := range b.Steps {
			if step.Role == "" || councilBlocked(step, kind) != "" {
				continue
			}
			readRoom(t, e.a, screenCouncil, sdui.Params{paramBoard: b.ID, paramForm: kind, "role": step.Role, "step": step.ID})
			break
		}
	}
}

func TestRoomDay(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c := e.card(b, "done", "Finished", e.a.now())
	for _, ag := range []Agent{e.developer("Dev"), e.agent(agentWriteArgs{Name: "QA", Roles: []string{"QA"}})} {
		_, err := e.a.tl.append(t.Context(), testWS, c.ID, Entry{Kind: entryPost, By: ag.address(), Text: "ready"})
		require.NoError(t, err)
	}
	_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error { c.State = stateDone; return nil })
	require.NoError(t, err)
	_, err = dayRunCommand(e.a, t.Context(), userCmd(nil), dayRunArgs{Cards: []string{c.ID}})
	require.NoError(t, err)
	days := e.a.days.Days(testWS)
	require.NotEmpty(t, days)
	for _, view := range []string{"", kindDayTalk, kindDayTidy} {
		readRoom(t, e.a, screenDay, sdui.Params{"day": days[0].ID, paramView: view})
	}
}

func TestRoomLeaveNamesTheLinkedBoard(t *testing.T) {
	a := newScreenEnv(t).a
	ev := pluginsdk.UIEvent{WorkspaceID: testWS, Route: screenTeam, Params: sdui.Params{paramBoard: "A"}, Action: actionLeave}
	for _, bad := range []link{{Workspace: testWS, Board: "B"}, {Workspace: "other", Board: "A"}, {Workspace: testWS}} {
		nav, err := a.leaveBoard(t.Context(), ev, linkStatus{link: bad})
		require.ErrorIs(t, err, pluginsdk.ErrGone)
		require.Nil(t, nav)
	}
	ev.Via = "another-plugin"
	_, err := a.leaveBoard(t.Context(), ev, linkStatus{link: link{Workspace: testWS, Board: "A"}})
	require.ErrorIs(t, err, errUserOnlyTeam)
}

func TestRoomGone(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	for route, params := range map[string]sdui.Params{
		screenTeam:     {paramBoard: b.ID, paramForm: formFill, "role": "unknown"},
		screenAgent:    {paramBoard: b.ID, paramAgent: "unknown"},
		screenWorkflow: {paramBoard: "unknown"},
		screenDay:      {"day": "unknown"},
		screenCouncil:  {paramBoard: b.ID, paramForm: formExperts, "role": b.Roles[0].ID, "step": "unknown"},
	} {
		_, err := e.a.roomScreen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: route, Params: params})
		require.ErrorIs(t, err, pluginsdk.ErrGone)
	}
}
