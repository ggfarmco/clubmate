package main_test

import (
	"encoding/json"
	"strings"
	"testing"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"

	"github.com/stretchr/testify/require"
)

func TestTwoRoomClients(t *testing.T) {
	f := newFlow(t)
	var b boardView
	require.NoError(t, f.user("factory.board-new", map[string]any{"template": "development", "title": "Rooms", "repo": f.repo}, &b))
	mac, pad := f.h.ScreenClient(t), f.h.ScreenClient(t)
	mac.Env = sdui.Env{Idiom: "desktop", Width: "regular", Input: "pointer"}
	pad.Env = sdui.Env{Idiom: "pad", Width: "regular", Input: "touch"}
	open := func(c *testutil.ScreenClient, route string, p sdui.Params) *testutil.OpenScreen {
		sc, err := c.Open(t.Context(), f.ws, route, p)
		require.NoError(t, err)
		return sc
	}
	draft := func(c *testutil.ScreenClient, route string, p sdui.Params, action, request string, fields map[string]string) func() contract.ScreenActed {
		sc := open(c, route, p)
		var raw any
		require.NoError(t, json.Unmarshal(sc.Tree(), &raw))
		var node, seen string
		var extra map[string]any
		var walk func(any)
		walk = func(data any) {
			switch n := data.(type) {
			case map[string]any:
				if n["type"] == "button" {
					on, _ := n["on"].(map[string]any)
					tap, _ := on["tap"].(map[string]any)
					if tap["action"] == action {
						node, _ = n["id"].(string)
						value, _ := tap["value"].(map[string]any)
						seen, _ = value["seen"].(string)
						extra = value
					}
				}
				for _, v := range n {
					walk(v)
				}
			case []any:
				for _, v := range n {
					walk(v)
				}
			}
		}
		walk(raw)
		require.NotEmpty(t, seen, "%s %s", route, action)
		id, _, ok := strings.Cut(node, "/form/")
		require.True(t, ok)
		values := extra
		for field, val := range fields {
			values[id+"/form/"+field] = val
		}
		return func() contract.ScreenActed {
			body, _ := json.Marshal(values)
			var result contract.ScreenActed
			require.NoError(t, c.Call(t.Context(), "ui.act", contract.ScreenAct{Workspace: f.ws, Route: route, Params: p, Node: node, Action: action, Value: body, Seen: seen, RequestID: request}, &result))
			if !result.OK {
				require.Nil(t, result.Nav)
				require.NotEmpty(t, values[id+"/form/developer/role"])
			}
			return result
		}
	}
	agent := func(c *testutil.ScreenClient, name string) (sdui.Params, func() contract.ScreenActed) {
		var ag struct{ ID, Runtime string }
		require.NoError(t, f.user("factory.agent-write", map[string]any{"name": name, "roles": []string{"Developer"}}, &ag))
		p := sdui.Params{"board": b.ID, "agent": ag.ID, "form": "edit"}
		return p, draft(c, "factory.agent", p, "save", "rq_"+name, map[string]string{"name": name, "roles": "Developer", "runtime": ag.Runtime, "model/claude": "", "effort/claude": "", "instructions": "Draft of " + name, "steps": "", "knowledge": "", "cards": "1"})
	}
	l, saveA := agent(mac, "Ada")
	r, saveB := agent(pad, "Ben")
	for _, send := range []func() contract.ScreenActed{saveB, saveA} {
		got := send()
		require.True(t, got.OK, "%+v", got)
	}
	require.Contains(t, string(open(mac, "factory.agent", l).Tree()), "Draft of Ada")
	require.Contains(t, string(open(pad, "factory.agent", r).Tree()), "Draft of Ben")
	p := sdui.Params{"board": b.ID, "role": "developer", "form": "instructions"}
	first := draft(mac, "factory.team", p, "textsApply", "rq_first", map[string]string{"developer/role": "one"})
	second := draft(pad, "factory.team", p, "textsApply", "rq_second", map[string]string{"developer/role": "unsent"})
	result := first()
	require.True(t, result.OK, "%+v", result)
	result = second()
	require.False(t, result.OK, "%+v", result)
	require.Equal(t, "stale", result.Code)
	require.Contains(t, string(open(mac, "factory.team", p).Tree()), "one")
}
