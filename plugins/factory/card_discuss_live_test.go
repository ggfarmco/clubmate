package main_test

import (
	"encoding/json"
	"strings"
	"testing"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"

	"github.com/stretchr/testify/require"
)

func TestDiscussThroughTheRegisteredGate(t *testing.T) {
	f := newPRFlow(t, "github.com")
	card, _, _ := f.toGate("security")
	client := f.h.ScreenClient(t)
	client.Env = sdui.Env{Idiom: "desktop", Width: "regular", Input: "pointer"}
	p := sdui.Params{"card": card, "request": f.openGate(card)}
	inbox, err := client.Open(t.Context(), "", "agents.inbox", nil)
	require.NoError(t, err)
	target := "gate:" + p["request"] + "?card=" + card
	inbox.Wait(t, func(w *testutil.ScreenWindow) bool { return strings.Contains(string(w.Tree()), target) })
	phone := f.h.ScreenClient(t)
	phone.Env = sdui.Env{Idiom: "phone", Width: "compact", Input: "touch"}
	gate, err := phone.Open(t.Context(), f.ws, "factory.gate", p)
	require.NoError(t, err)
	require.Contains(t, string(gate.Tree()), "Approve")
	press := func(action string, fields map[string]any) contract.ScreenActed {
		t.Helper()
		sc, err := client.Open(t.Context(), f.ws, "factory.gate", p)
		require.NoError(t, err)
		type wireNode struct {
			ID       string
			Type     string
			Props    map[string]any
			On       map[string]sdui.Action
			Children []wireNode
		}
		var root, button wireNode
		require.NoError(t, json.Unmarshal(sc.Tree(), &root))
		var visit func(wireNode)
		visit = func(n wireNode) {
			if n.Type == "button" && n.Props["action"] == action {
				button = n
			}
			for _, ch := range n.Children {
				visit(ch)
			}
		}
		visit(root)
		require.NotEmpty(t, button.ID)
		if action == "discuss" {
			require.True(t, strings.Contains(string(sc.Tree()), "model.codex"), "missing Codex in the catalog")
			require.NotContains(t, string(sc.Tree()), "agentDraft")
			for k, v := range button.On[sdui.OnTap].Value.(map[string]any) {
				fields[k] = v
			}
		}
		raw, err := json.Marshal(fields)
		require.NoError(t, err)
		act := contract.ScreenAct{Workspace: f.ws, Route: "factory.gate", Params: p, Node: button.ID, Action: action, Value: raw, RequestID: "rq_" + action}
		var reply contract.ScreenActed
		require.NoError(t, client.Call(t.Context(), "ui.act", act, &reply))
		require.True(t, reply.OK, "%+v", reply)
		return reply
	}
	nav := press("discussOpen", nil).Nav
	require.NotNil(t, nav)
	require.NotNil(t, nav.Replace)
	p = nav.Replace.Params
	press("discuss", map[string]any{"agent": "codex", "model.codex": "default", "effort.codex": "default"})
	var rows []agentsapi.Session
	require.NoError(t, f.user("agents.sessions", map[string]any{}, &rows))
	for _, row := range rows {
		if row.CardDiscussion != nil && row.CardDiscussion.Request == p["request"] {
			require.Equal(t, "codex", row.Agent)
			inbox.Wait(t, func(w *testutil.ScreenWindow) bool {
				return strings.Contains(string(w.Tree()), `"talk":{"session":"`+row.ID+`"`)
			})
			return
		}
	}
	t.Fatal("no session for the discussion")
}
