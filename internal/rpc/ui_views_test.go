package rpc_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/plugin"
	"clubmate/internal/rpc"
	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
)

func manifestJSON(id, contributes string) string {
	return fmt.Sprintf(`{"id":%q,"name":%q,"version":"0.1.0","protocol":1,"command":["echo"],"contributes":%s}`, id, id, contributes)
}

func TestViewOwnsForeignSlot(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t,
		manifestJSON("alpha", `{"sections":[{"id":"alpha","title":"Alpha"}]}`),
		manifestJSON("beta", `{"views":[{"slot":"alpha.sidebar"}]}`),
	))
	testutil.Eventually(t, func() bool {
		st := h.Sup.Statuses()
		return len(st) == 2 && st[0].State == plugin.StateRunning && st[1].State == plugin.StateRunning
	}, 5*time.Second)
	p := h.CreateWorkspace(t, "demo")
	c := h.Client(t)
	tree := map[string]any{"type": "empty", "props": map[string]any{"text": "x"}}
	render := func(plugin, slot string) error {
		return h.PluginCall(t, plugin, "ui.render", map[string]any{"workspaceId": p.ID, "slot": slot, "tree": tree})
	}
	require.NoError(t, render("beta", "alpha.sidebar"))
	assert.ErrorIs(t, render("alpha", "alpha.sidebar"), rpc.ErrInvalidParams)
	require.NoError(t, render("alpha", "alpha.main"))
	require.NoError(t, render("alpha", "alpha.status"))
	var res map[string]any
	require.NoError(t, c.Call(t.Context(), "ui.event", map[string]any{"workspaceId": p.ID, "slot": "alpha.sidebar", "nodeId": "x", "action": "say", "value": "hi"}, &res))
	assert.Equal(t, "beta", res["plugin"])
}

func TestWorkspaceDeleteDropsSlots(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t, manifestJSON("alpha", `{"sections":[{"id":"alpha","title":"Alpha"}]}`)))
	testutil.Eventually(t, func() bool {
		st := h.Sup.Statuses()
		return len(st) == 1 && st[0].State == plugin.StateRunning
	}, 5*time.Second)
	p := h.CreateWorkspace(t, "demo")
	c := h.Client(t)
	tree := map[string]any{"type": "empty", "props": map[string]any{"text": "x"}}
	require.NoError(t, h.PluginCall(t, "alpha", "ui.render", map[string]any{"workspaceId": p.ID, "slot": "alpha.main", "tree": tree}))
	require.NoError(t, c.Call(t.Context(), "workspace.delete", map[string]string{"id": p.ID}, nil))
	var views []internalsdui.SlotView
	require.NoError(t, c.Call(t.Context(), "ui.get", map[string]string{"workspaceId": p.ID}, &views))
	assert.Equal(t, []internalsdui.SlotView{}, views)
}

func TestAppScopeSlots(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t,
		manifestJSON("alpha", `{"sections":[{"id":"alpha","title":"Alpha","scope":"app"}]}`),
		manifestJSON("beta", `{"sections":[{"id":"beta","title":"Beta"}]}`),
	))
	testutil.Eventually(t, func() bool {
		st := h.Sup.Statuses()
		return len(st) == 2 && st[0].State == plugin.StateRunning && st[1].State == plugin.StateRunning
	}, 5*time.Second)
	p := h.CreateWorkspace(t, "demo")
	c := h.Client(t)
	tree := map[string]any{"type": "empty", "props": map[string]any{"text": "x"}}
	render := func(plugin, workspaceID, slot string) error {
		return h.PluginCall(t, plugin, "ui.render", map[string]any{"workspaceId": workspaceID, "slot": slot, "tree": tree})
	}
	require.NoError(t, render("alpha", "", "alpha.main"))
	assert.ErrorIs(t, render("alpha", p.ID, "alpha.sidebar"), rpc.ErrInvalidParams)
	assert.ErrorIs(t, render("beta", "", "beta.main"), rpc.ErrInvalidParams)
	require.NoError(t, render("beta", p.ID, "beta.main"))

	var app, ws []internalsdui.SlotView
	require.NoError(t, c.Call(t.Context(), "ui.get", map[string]string{"workspaceId": ""}, &app))
	require.NoError(t, c.Call(t.Context(), "ui.get", map[string]string{"workspaceId": p.ID}, &ws))
	require.Len(t, app, 1)
	assert.Equal(t, "alpha.main", app[0].Slot)
	require.Len(t, ws, 1)
	assert.Equal(t, "beta.main", ws[0].Slot)

	event := func(workspaceID, slot string) error {
		return c.Call(t.Context(), "ui.event", map[string]any{"workspaceId": workspaceID, "slot": slot, "nodeId": "x", "action": "say", "value": "hi"}, nil)
	}
	assert.ErrorIs(t, event("", "beta.main"), rpc.ErrInvalidParams)
	assert.ErrorIs(t, event(p.ID, "alpha.main"), rpc.ErrInvalidParams)
	assert.NoError(t, event("", "alpha.main"))

	var sub struct {
		Subscription string `json:"subscription"`
	}
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": ""}, &sub))
	var present []string
	require.NoError(t, c.Call(t.Context(), "ui.presence", struct{}{}, &present))
	assert.Empty(t, present)
	require.NoError(t, c.Call(t.Context(), "ui.unsubscribe", map[string]string{"subscription": sub.Subscription}, nil))
	noUIEvents(t, h)
}

func noUIEvents(t *testing.T, h *testutil.PluginHarness) {
	t.Helper()
	testutil.Never(t, func() bool {
		events, err := h.Bus.Read(t.Context(), "ui.*", 0, 1)
		return err != nil || len(events) > 0
	}, 200*time.Millisecond)
}

func TestDeltaSubscriberGetsRefsAgainstLastSentTree(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t, manifestJSON("alpha", `{"sections":[{"id":"alpha","title":"Alpha"}]}`)))
	testutil.Eventually(t, func() bool {
		st := h.Sup.Statuses()
		return len(st) == 1 && st[0].State == plugin.StateRunning
	}, 5*time.Second)
	p := h.CreateWorkspace(t, "demo")
	render := func(text string) {
		tree := map[string]any{"type": "stack", "props": map[string]any{"direction": "vertical"}, "children": []any{
			map[string]any{"type": "text", "props": map[string]any{"text": "a line that stays the same"}},
			map[string]any{"type": "text", "props": map[string]any{"text": text}},
		}}
		require.NoError(t, h.PluginCall(t, "alpha", "ui.render", map[string]any{"workspaceId": p.ID, "slot": "alpha.sidebar", "tree": tree}))
	}
	render("a first line that keeps growing")
	c := h.Client(t)
	var plain, delta, appends struct {
		Subscription string `json:"subscription"`
	}
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]any{"workspaceId": p.ID}, &plain))
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]any{"workspaceId": p.ID, "delta": true}, &delta))
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]any{"workspaceId": p.ID, "delta": true, "append": true}, &appends))
	frames := func() map[string]map[string]any {
		got := map[string]map[string]any{}
		for len(got) < 3 {
			select {
			case n := <-c.Notifications():
				var params struct {
					Subscription string         `json:"subscription"`
					View         map[string]any `json:"view"`
				}
				require.NoError(t, json.Unmarshal(n.Params, &params))
				if params.View["slot"] == "alpha.sidebar" {
					got[params.Subscription] = params.View
				}
			case <-time.After(2 * time.Second):
				require.FailNow(t, "missing ui.updated")
			}
		}
		return got
	}
	replay := frames()
	assert.Contains(t, replay[delta.Subscription], "tree")
	render("a first line that keeps growing, then more")
	next := frames()
	assert.Contains(t, next[plain.Subscription], "tree")
	assert.NotContains(t, next[plain.Subscription], "delta")
	assert.Equal(t, map[string]any{
		"workspaceId": p.ID, "slot": "alpha.sidebar", "owner": "alpha", "rev": float64(2), "base": float64(1),
		"delta": map[string]any{"type": "stack", "props": map[string]any{"direction": "vertical"}, "children": []any{
			map[string]any{"ref": []any{float64(0)}},
			map[string]any{"type": "text", "props": map[string]any{"text": "a first line that keeps growing, then more"}},
		}},
	}, next[delta.Subscription])
	assert.Equal(t, map[string]any{"type": "stack", "props": map[string]any{"direction": "vertical"}, "children": []any{
		map[string]any{"ref": []any{float64(0)}},
		map[string]any{"type": "text", "props": map[string]any{"text": map[string]any{"append": ", then more"}}},
	}}, next[appends.Subscription]["delta"])
}

func TestRenderDeltaResolvesAgainstCurrentRev(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t, manifestJSON("alpha", `{"sections":[{"id":"alpha","title":"Alpha"}]}`)))
	testutil.Eventually(t, func() bool {
		st := h.Sup.Statuses()
		return len(st) == 1 && st[0].State == plugin.StateRunning
	}, 5*time.Second)
	p := h.CreateWorkspace(t, "demo")
	base := `{"type":"stack","props":{"direction":"vertical"},"children":[{"type":"text","props":{"text":"a line that stays the same"}},{"type":"text","props":{"text":"growing"}}]}`
	require.NoError(t, h.PluginCall(t, "alpha", "ui.render", map[string]any{"workspaceId": p.ID, "slot": "alpha.sidebar", "tree": json.RawMessage(base)}))
	delta := json.RawMessage(`{"type":"stack","props":{"direction":"vertical"},"children":[{"ref":[0]},{"type":"text","props":{"text":{"append":", then more"}}}]}`)
	require.NoError(t, h.PluginCall(t, "alpha", "ui.render", map[string]any{"workspaceId": p.ID, "slot": "alpha.sidebar", "base": 1, "delta": delta}))
	var views []internalsdui.SlotView
	require.NoError(t, h.Client(t).Call(t.Context(), "ui.get", map[string]string{"workspaceId": p.ID}, &views))
	i := slices.IndexFunc(views, func(v internalsdui.SlotView) bool { return v.Slot == "alpha.sidebar" })
	require.GreaterOrEqual(t, i, 0)
	assert.Equal(t, int64(2), views[i].Rev)
	assert.JSONEq(t, `{"type":"stack","props":{"direction":"vertical"},"children":[{"type":"text","props":{"text":"a line that stays the same"}},{"type":"text","props":{"text":"growing, then more"}}]}`, string(views[i].Tree))
	err := h.PluginCall(t, "alpha", "ui.render", map[string]any{"workspaceId": p.ID, "slot": "alpha.sidebar", "base": 1, "delta": delta})
	remote, ok := errors.AsType[*rpc.RemoteError](err)
	require.True(t, ok, err)
	assert.Equal(t, -32016, remote.Code)
}
