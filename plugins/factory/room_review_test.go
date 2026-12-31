package main

import (
	"encoding/json"
	"strings"
	"testing"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"

	"github.com/stretchr/testify/require"
)

func roomNext(t *testing.T, a *app, route string, p sdui.Params, action, value, prefix string) sdui.Params {
	t.Helper()
	raw, _ := json.Marshal(value)
	result, err := a.roomPress(t.Context(), pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: testWS, Route: route, Params: p, Action: action, NodeID: prefix + "button", Value: raw})
	require.NoError(t, err)
	require.NotNil(t, result.Nav)
	require.NotNil(t, result.Nav.Replace)
	return result.Nav.Replace.Params
}

func TestRoomWorkflowSettings(t *testing.T) {
	for _, prefix := range []string{"", touchPrefix} {
		e := newScreenEnv(t)
		b := e.board()
		p := sdui.Params{paramBoard: b.ID, paramForm: formMerge}
		pick := roomNext(t, e.a, screenWorkflow, p, actionChoose, choiceEndsPrefix+endsPR, prefix)
		apply := roomAction(t, e.a, screenWorkflow, pick, actionApply, prefix, map[string]any{})
		wrong := apply
		wrong.Params = sdui.Params{paramBoard: b.ID, paramForm: formBranches}
		_, err := e.a.roomPress(t.Context(), wrong)
		require.Error(t, err)
		_, err = e.a.roomPress(t.Context(), apply)
		require.NoError(t, err)
		now, _ := e.a.store.board(testWS, b.ID)
		require.Equal(t, endsPR, now.Ends)
		p = sdui.Params{paramBoard: b.ID, paramForm: formBranches}
		id := prefix + howtoPage(b.ID) + "/form"
		sc := readRoom(t, e.a, screenWorkflow, p)
		require.Empty(t, findNodes(sc.Tree, func(n sdui.Node) bool {
			return n.Props["action"] == "branchesDraft" || n.Props["action"] == actionBranch
		}))
		invalid := roomAction(t, e.a, screenWorkflow, p, actionApply, prefix, map[string]any{id + "/name": "work/{bad}", id + "/base": now.Base})
		refused, err := e.a.roomPress(t.Context(), invalid)
		require.ErrorContains(t, err, "{bad}")
		require.Nil(t, refused.Nav)
		name := "work/{number}-{slug}"
		save := roomAction(t, e.a, screenWorkflow, p, actionApply, prefix, map[string]any{id + "/name": name, id + "/base": now.Base})
		_, err = e.a.roomPress(t.Context(), save)
		require.NoError(t, err)
		now, _ = e.a.store.board(testWS, b.ID)
		require.Equal(t, name, now.BranchName)
	}
}

func TestRoomNestedAssignment(t *testing.T) {
	for _, makeNew := range []bool{false, true} {
		e := newScreenEnv(t)
		b := e.board()
		ada, ben := e.developer("Ada"), e.developer("Ben")
		p := sdui.Params{paramBoard: b.ID, paramForm: formFill, "role": "developer"}
		choose := func(p sdui.Params, v string) sdui.Params { return roomNext(t, e.a, screenTeam, p, actionChoose, v, "") }
		first := choose(p, string(ada.address()))
		nested := choose(first, choiceNewAgent)
		require.NotEmpty(t, first["seen"])
		require.Equal(t, first["seen"], nested["seen"])
		if makeNew {
			id := teamPage(b.ID) + "/form/"
			fields := map[string]any{id + "name": "Cam", id + "roles": "Developer", id + "runtime": defaultRuntime, id + "model/claude": "", id + "effort/claude": "", id + "instructions": "typed", id + "steps": "", id + "knowledge": ""}
			made, err := e.a.roomPress(t.Context(), roomAction(t, e.a, screenTeam, nested, actionMake, "", fields))
			require.NoError(t, err)
			back := made.Nav.Replace.Params
			require.NotEqual(t, first["seen"], back["seen"])
			_, err = e.a.roomPress(t.Context(), roomAction(t, e.a, screenTeam, back, actionApply, "", map[string]any{}))
			require.NoError(t, err)
			now, _ := e.a.store.board(testWS, b.ID)
			role, _ := roleOf(now, "developer")
			got := e.a.workers(testWS, role)
			require.Len(t, got, 2)
			require.Contains(t, got, ben.address())
			require.NotContains(t, got, ada.address())
			continue
		}
		other := choose(p, string(ben.address()))
		_, err := e.a.roomPress(t.Context(), roomAction(t, e.a, screenTeam, other, actionApply, touchPrefix, map[string]any{}))
		require.NoError(t, err)
		back := roomNext(t, e.a, screenTeam, nested, actionCloseForm, "", "")
		require.Equal(t, first["seen"], back["seen"])
		retry := roomAction(t, e.a, screenTeam, back, actionApply, "", map[string]any{})
		result, err := e.a.roomPress(t.Context(), retry)
		require.ErrorIs(t, err, errRoomChanged)
		require.Nil(t, result.Nav)
		require.Contains(t, string(retry.Value), string(ben.address()))
		now, _ := e.a.store.board(testWS, b.ID)
		role, _ := roleOf(now, "developer")
		require.Equal(t, []Address{ada.address()}, e.a.workers(testWS, role))
	}
}

func TestRoomRuleRefusal(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	p := sdui.Params{paramBoard: b.ID, paramForm: formMerge}
	q := roomNext(t, e.a, screenWorkflow, p, actionChoose, choiceAddRule, "")
	for _, prefix := range []string{"", touchPrefix} {
		fields := map[string]any{}
		for _, n := range findNodes(readRoom(t, e.a, screenWorkflow, q).Tree, func(n sdui.Node) bool {
			return n.Type == "textField" && strings.HasPrefix(n.ID, touchPrefix) == (prefix != "")
		}) {
			if strings.HasSuffix(n.ID, "/name") {
				fields[n.ID] = "payments"
			}
			if strings.HasSuffix(n.ID, "/path") {
				fields[n.ID] = "../payments"
			}
		}
		require.Len(t, fields, 2)
		ev := roomAction(t, e.a, screenWorkflow, q, actionRuleAdd, prefix, fields)
		result, err := e.a.roomPress(t.Context(), ev)
		require.ErrorContains(t, err, errTextRule)
		require.Nil(t, result.Nav)
		require.Contains(t, string(ev.Value), "../payments")
		ev.Value = []byte(strings.Replace(string(ev.Value), "../payments", "plugins/payments/", 1))
		result, err = e.a.roomPress(t.Context(), ev)
		require.NoError(t, err)
		require.NotNil(t, result.Nav)
		require.Contains(t, result.Nav.Replace.Params["picks"], "payments")
	}
}

func TestRoomLocalFormEdits(t *testing.T) {
	for _, prefix := range []string{"", touchPrefix} {
		e := newScreenEnv(t)
		b := e.board()
		ag := e.developer("Ada")
		e.a.warmRuntimes(t.Context(), testWS)
		b, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, Editor{By: userLocal}, func(b *Board) error {
			for i, s := range b.Steps {
				if s.Role == "qa" {
					b.Steps[i].Role = "developer"
					b.Steps[i].Instructions = ""
				}
			}
			return nil
		})
		require.NoError(t, err)
		p := sdui.Params{paramBoard: b.ID, paramForm: formTexts, "role": "developer"}
		id := prefix + teamPage(b.ID)
		sc := readRoom(t, e.a, screenTeam, p)
		add := findNodes(sc.Tree, func(n sdui.Node) bool { return n.ID == id+textsAdd+"qa" })
		require.Len(t, add, 1)
		action := add[0].On[sdui.OnTap]
		require.Equal(t, sdui.DoSet, action.Do)
		require.Equal(t, "bool", sc.State[action.State].Type)
		key := id + "/form/developer/"
		draft := map[string]any{key + keyOfRole: "shared text", key + keyOfStep + "qa": "step text", key + keyOfStep + "dev": ""}
		save := roomAction(t, e.a, screenTeam, p, actionTextsApply, prefix, draft)
		_, err = e.a.roomPress(t.Context(), save)
		require.NoError(t, err)
		now, _ := e.a.store.board(testWS, b.ID)
		role, _ := roleOf(now, "developer")
		step, _ := stepOf(now, "qa")
		require.Equal(t, "shared text", role.Instructions)
		require.Equal(t, "step text", step.Instructions)
		p = sdui.Params{paramBoard: b.ID, paramAgent: ag.ID, paramForm: formEdit}
		id = prefix + agentPage(ag.ID, b.ID) + "/form/"
		for range 2 {
			profile := readRoom(t, e.a, screenAgent, p)
			for _, key := range []string{"runtime", "cards", "model/codex", "effort/codex", "instructions"} {
				fields := findNodes(profile.Tree, func(n sdui.Node) bool { return n.ID == id+key })
				require.Len(t, fields, 1, key)
				require.Empty(t, fields[0].Props["action"])
				require.Empty(t, fields[0].On)
			}
		}
		fields := map[string]any{id + "name": "Ada", id + "roles": "Developer", id + "runtime": runtimeCodex, id + "model/codex": "", id + "effort/codex": "", id + "model/claude": "old", id + "instructions": "typed first", id + "steps": "", id + "cards": "3", id + "knowledge": ""}
		save = roomAction(t, e.a, screenAgent, p, actionSave, prefix, fields)
		_, err = e.a.roomPress(t.Context(), save)
		require.NoError(t, err)
		stored, _ := e.a.store.agent(testWS, ag.ID)
		require.Equal(t, "typed first", stored.Instructions)
		require.Equal(t, 3, stored.CardsAtOnce)
		require.Equal(t, runtimeCodex, stored.Runtime)
		require.Empty(t, stored.Model)
	}
}
