package rpc_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/plugin"
	"clubmate/internal/rpc"
	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

type actReply struct {
	Result json.RawMessage             `json:"result"`
	Revs   map[string]internalsdui.Rev `json:"revs"`
	Nav    *sdui.Nav                   `json:"nav"`
}

type echoedAct struct {
	Event pluginsdk.UIEvent `json:"event"`
}

func actHarness(t *testing.T, env ...string) (*testutil.PluginHarness, string) {
	t.Helper()
	h := testutil.NewHarness(t, plugin.WithEnv(env...))
	h.Start(t, testutil.EchoPluginDirAs(t,
		manifestJSON("alpha", `{"sections":[{"id":"alpha","title":"Alpha"}],"screens":[{"id":"alpha.list"},{"id":"alpha.item","params":["id"]}]}`),
		manifestJSON("beta", `{"sections":[{"id":"beta","title":"Beta","scope":"app"}],"screens":[{"id":"beta.home"}]}`),
	))
	return h, h.CreateWorkspace(t, "demo").ID
}

func actOn(workspaceID, action string, extra map[string]any) map[string]any {
	req := map[string]any{"workspaceId": workspaceID, "route": "alpha.item", "params": sdui.Params{"id": "7"}, "action": action}
	for k, v := range extra {
		req[k] = v
	}
	return req
}

func TestActReturnsTheRevOfTheScreenItChanged(t *testing.T) {
	h, ws := actHarness(t, "ECHO_ACT_SCREEN=alpha.item")
	sub := h.OpenScreen(t, ws, "alpha.item", sdui.Params{"id": "7"})
	first := h.WaitScreen(t, sub, func(f internalsdui.Frame) bool { return len(f.Tree) > 0 })
	var reply actReply
	require.NoError(t, h.Client(t).Call(t.Context(), "ui.act", actOn(ws, "bump", map[string]any{"requestId": "r1"}), &reply))
	changed := h.WaitScreen(t, sub, func(f internalsdui.Frame) bool { return len(f.Ops) > 0 })
	assert.Greater(t, changed.Rev, first.Rev)
	assert.Equal(t, map[string]internalsdui.Rev{"alpha.item?id=7": {Epoch: changed.Epoch, N: changed.Rev}}, reply.Revs)
	assert.JSONEq(t, `"r1"`, string(reply.Result))
	assert.Equal(t, &sdui.Nav{Pop: true}, reply.Nav)
}

func TestActReachesThePluginWhenTheScreenIsClosed(t *testing.T) {
	h, ws := actHarness(t)
	req := actOn(ws, "say", map[string]any{"requestId": "r1", "device": "phone", "nodeId": "row"})
	var fromUser, fromPlugin struct {
		Result echoedAct                   `json:"result"`
		Revs   map[string]internalsdui.Rev `json:"revs"`
	}
	require.NoError(t, h.Client(t).Call(t.Context(), "ui.act", req, &fromUser))
	require.NoError(t, h.PluginCallResult(t, "beta", "ui.act", req, &fromPlugin))
	got := fromUser.Result.Event
	assert.Equal(t, []string{"alpha.item", "r1", "row", "", ""}, []string{got.Route, got.RequestID, got.NodeID, got.Slot, got.Device})
	assert.Equal(t, sdui.Params{"id": "7"}, got.Params)
	assert.Equal(t, "phone", fromPlugin.Result.Event.Device)
	assert.Empty(t, fromUser.Revs)
}

func TestActFromAnAgentIsRefusedForAConfirmAction(t *testing.T) {
	h, ws := actHarness(t)
	c := h.Client(t)
	agent := map[string]any{"agent": true}
	assert.ErrorIs(t, c.Call(t.Context(), "ui.act", actOn(ws, "say", agent), nil), rpc.ErrDenied)
	h.OpenScreen(t, ws, "alpha.item", sdui.Params{"id": "7"})
	tap := func(a sdui.Action) map[string]sdui.Action { return map[string]sdui.Action{sdui.OnTap: a} }
	screen := sdui.Screen{Tree: sdui.VStack(
		sdui.Node{Type: "button", ID: "rm", Props: map[string]any{"label": "Delete"}, On: tap(sdui.Action{Do: sdui.DoEvent, Action: "delete", Confirm: map[string]any{"$": "format('Delete {0}?', 'it')"}})},
		sdui.Node{Type: "button", ID: "stop", Props: map[string]any{"label": "Kill", "confirm": "Kill it?"}, On: tap(sdui.Event("kill"))},
		sdui.Node{Type: "form", ID: "edit", On: map[string]sdui.Action{sdui.OnSubmit: sdui.Event("save")}, Children: []sdui.Node{
			{Type: "button", ID: "go", Props: map[string]any{"label": "Save", "confirm": "Overwrite?"}},
		}},
	)}
	require.NoError(t, h.PluginCall(t, "alpha", "ui.screen.render", map[string]any{"workspaceId": ws, "route": "alpha.item", "params": sdui.Params{"id": "7"}, "screen": screen}))
	for _, action := range []string{"delete", "kill", "save"} {
		for _, who := range []map[string]any{agent, {"caller": "agt_0123456789abcdef"}} {
			err := c.Call(t.Context(), "ui.act", actOn(ws, action, who), nil)
			assert.ErrorIs(t, err, rpc.ErrDenied, action)
			assert.ErrorContains(t, err, "needs the user's confirmation", action)
		}
		assert.ErrorContains(t, c.Call(t.Context(), "ui.act", actOn(ws, action, nil), nil), "unknown action", action)
	}
	assert.NoError(t, c.Call(t.Context(), "ui.act", actOn(ws, "say", agent), nil))
}

func TestActOnADisabledPluginIsRefused(t *testing.T) {
	h, ws := actHarness(t)
	require.NoError(t, h.Control.SetEnabled(t.Context(), "alpha", false))
	assert.ErrorContains(t, h.Client(t).Call(t.Context(), "ui.act", actOn(ws, "say", nil), nil), "plugin disabled: alpha")
}

func TestActOnAForeignWorkspaceScopeIsRefused(t *testing.T) {
	h, ws := actHarness(t)
	c := h.Client(t)
	for route, workspaceID := range map[string]string{"beta.home": ws, "alpha.list": ""} {
		err := c.Call(t.Context(), "ui.act", map[string]any{"workspaceId": workspaceID, "route": route, "action": "say"}, nil)
		assert.ErrorIs(t, err, rpc.ErrInvalidParams, route)
	}
}
