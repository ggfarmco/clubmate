package rpc_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/plugin"
	"clubmate/internal/rpc"
	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/internal/workspace"
	"clubmate/pkg/sdui"
)

func manifestJSON(id, contributes string) string {
	return fmt.Sprintf(`{"id":%q,"name":%q,"version":"0.1.0","protocol":1,"command":["echo"],"contributes":%s}`, id, id, contributes)
}

func pluginCommands(t *testing.T, h *testutil.PluginHarness) []rpc.Command {
	t.Helper()
	var cmds []rpc.Command
	require.NoError(t, h.Client(t).Call(t.Context(), "command.list", struct{}{}, &cmds))
	return slices.DeleteFunc(cmds, func(c rpc.Command) bool { return c.Plugin == "core" })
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

func TestSettingsSlotIsAppScopeAndRoutesEvents(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t,
		manifestJSON("alpha", `{"sections":[{"id":"alpha","title":"Alpha"}]}`),
		manifestJSON("beta", `{"views":[{"slot":"beta.settings"}]}`),
	))
	testutil.Eventually(t, func() bool {
		st := h.Sup.Statuses()
		return len(st) == 2 && st[0].State == plugin.StateRunning && st[1].State == plugin.StateRunning
	}, 5*time.Second)
	p := h.CreateWorkspace(t, "demo")
	c := h.Client(t)
	tree := map[string]any{"type": "empty", "props": map[string]any{"text": "x"}}
	render := func(plugin, workspaceID string) error {
		return h.PluginCall(t, plugin, "ui.render", map[string]any{"workspaceId": workspaceID, "slot": "beta.settings", "tree": tree})
	}
	require.NoError(t, render("beta", ""))
	assert.ErrorIs(t, render("alpha", ""), rpc.ErrInvalidParams)
	assert.ErrorIs(t, render("beta", p.ID), rpc.ErrInvalidParams)
	var views []internalsdui.SlotView
	require.NoError(t, c.Call(t.Context(), "ui.get", map[string]string{"workspaceId": ""}, &views))
	i := slices.IndexFunc(views, func(v internalsdui.SlotView) bool { return v.Slot == "beta.settings" })
	require.GreaterOrEqual(t, i, 0)
	assert.Equal(t, "beta", views[i].Owner)
	event := func(workspaceID string, res any) error {
		return c.Call(t.Context(), "ui.event", map[string]any{"workspaceId": workspaceID, "slot": "beta.settings", "nodeId": "x", "action": "say", "value": "hi"}, res)
	}
	var res map[string]any
	require.NoError(t, event("", &res))
	assert.Equal(t, "beta", res["plugin"])
	assert.ErrorIs(t, event(p.ID, &res), rpc.ErrInvalidParams)
}

func TestDeclaredExtraSlot(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t, manifestJSON("alpha", `{"sections":[{"id":"alpha","title":"Alpha","slots":["review"]}]}`)))
	testutil.Eventually(t, func() bool {
		st := h.Sup.Statuses()
		return len(st) == 1 && st[0].State == plugin.StateRunning
	}, 5*time.Second)
	p := h.CreateWorkspace(t, "demo")
	tree := map[string]any{"type": "empty", "props": map[string]any{"text": "x"}}
	render := func(slot string) error {
		return h.PluginCall(t, "alpha", "ui.render", map[string]any{"workspaceId": p.ID, "slot": slot, "tree": tree})
	}
	require.NoError(t, render("alpha.review"))
	assert.ErrorIs(t, render("alpha.other"), rpc.ErrInvalidParams)
	var res map[string]any
	require.NoError(t, h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": p.ID, "slot": "alpha.review", "nodeId": "x", "action": "say", "value": "hi"}, &res))
	assert.Equal(t, "alpha", res["plugin"])
}

func TestLargeDocumentRoundTrips(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t, manifestJSON("alpha", `{"sections":[{"id":"alpha","title":"Alpha","rail":false,"slots":["popup"]}]}`)))
	testutil.Eventually(t, func() bool {
		st := h.Sup.Statuses()
		return len(st) == 1 && st[0].State == plugin.StateRunning
	}, 5*time.Second)
	p := h.CreateWorkspace(t, "demo")
	html := strings.Repeat("<p>x</p>", 10<<20/8)
	tree := sdui.Document("d", sdui.DocumentProps{HTML: html, Path: "/r/a.md", Rev: 1})
	require.NoError(t, h.PluginCall(t, "alpha", "ui.render", map[string]any{"workspaceId": p.ID, "slot": "alpha.popup", "tree": tree}))
	var views []internalsdui.SlotView
	require.NoError(t, h.Client(t).Call(t.Context(), "ui.get", map[string]string{"workspaceId": p.ID}, &views))
	i := slices.IndexFunc(views, func(v internalsdui.SlotView) bool { return v.Slot == "alpha.popup" })
	require.GreaterOrEqual(t, i, 0)
	n, err := views[i].Node()
	require.NoError(t, err)
	assert.Equal(t, html, n.Props["html"])
}

func TestPresenceEvents(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t)
	p := h.CreateWorkspace(t, "demo")
	c := h.Client(t)
	var subs [2]struct {
		Subscription string `json:"subscription"`
	}
	for i := range subs {
		require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": p.ID}, &subs[i]))
	}
	var present []string
	require.NoError(t, c.Call(t.Context(), "ui.presence", struct{}{}, &present))
	assert.Equal(t, []string{p.ID}, present)
	for i := range subs {
		require.NoError(t, c.Call(t.Context(), "ui.unsubscribe", map[string]string{"subscription": subs[i].Subscription}, nil))
	}
	require.NoError(t, c.Call(t.Context(), "ui.presence", struct{}{}, &present))
	assert.Empty(t, present)
	events := testutil.WaitEvents(t, h.Bus, "ui.*", func(e []bus.Event) bool { return len(e) >= 2 })
	require.Len(t, events, 2)
	assert.Equal(t, "ui.opened", events[0].Topic)
	assert.Equal(t, "ui.idle", events[1].Topic)
	assert.JSONEq(t, fmt.Sprintf(`{"workspace":%q}`, p.ID), string(events[0].Payload))
}

func TestSubscribeUnknownWorkspace(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t)
	c := h.Client(t)
	err := c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": "prj_0123456789abcdef"}, nil)
	require.ErrorIs(t, err, rpc.ErrNotFound)
	var present []string
	require.NoError(t, c.Call(t.Context(), "ui.presence", struct{}{}, &present))
	assert.Empty(t, present)
	noUIEvents(t, h)
}

func TestSubscribeWithoutPresence(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t)
	p := h.CreateWorkspace(t, "demo")
	c := h.Client(t)
	var sub struct {
		Subscription string `json:"subscription"`
	}
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]any{"workspaceId": p.ID, "presence": false}, &sub))
	var present []string
	require.NoError(t, c.Call(t.Context(), "ui.presence", struct{}{}, &present))
	require.NoError(t, c.Call(t.Context(), "ui.unsubscribe", map[string]string{"subscription": sub.Subscription}, nil))
	assert.Empty(t, present)
	noUIEvents(t, h)
}

func TestWorkspaceTouchOrdersList(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t)
	older := h.CreateWorkspace(t, "older")
	h.CreateWorkspace(t, "newer")
	c := h.Client(t)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": older.ID}, nil))
	var list []workspace.Workspace
	require.NoError(t, c.Call(t.Context(), "workspace.list", struct{}{}, &list))
	require.Len(t, list, 2)
	assert.Nil(t, list[0].LastOpenedAt)
	assert.Nil(t, list[1].LastOpenedAt)
	require.NoError(t, c.Call(t.Context(), "workspace.touch", map[string]string{"id": older.ID}, nil))
	require.NoError(t, c.Call(t.Context(), "workspace.list", struct{}{}, &list))
	assert.Equal(t, older.ID, list[0].ID)
	assert.NotNil(t, list[0].LastOpenedAt)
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

func TestHiddenCommandListed(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t, manifestJSON("alpha", `{"commands":[{"id":"alpha.secret","title":"Secret","hidden":true},{"id":"alpha.open","title":"Open"}]}`)))
	testutil.Eventually(t, func() bool { return h.Sup.Statuses()[0].State == plugin.StateRunning }, 5*time.Second)
	assert.ElementsMatch(t, []rpc.Command{
		{CommandDef: rpc.CommandDef{ID: "alpha.secret", Title: "Secret", Hidden: true}, Plugin: "alpha", Running: true},
		{CommandDef: rpc.CommandDef{ID: "alpha.open", Title: "Open"}, Plugin: "alpha", Running: true},
	}, pluginCommands(t, h))
}

func TestCommandConfirmListed(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t, manifestJSON("alpha", `{"commands":[{"id":"alpha.drop","title":"Drop","confirm":"Sure?"},{"id":"alpha.open","title":"Open"}]}`)))
	testutil.Eventually(t, func() bool { return h.Sup.Statuses()[0].State == plugin.StateRunning }, 5*time.Second)
	assert.ElementsMatch(t, []rpc.Command{
		{CommandDef: rpc.CommandDef{ID: "alpha.drop", Title: "Drop", Confirm: "Sure?"}, Plugin: "alpha", Running: true},
		{CommandDef: rpc.CommandDef{ID: "alpha.open", Title: "Open"}, Plugin: "alpha", Running: true},
	}, pluginCommands(t, h))
}

func TestArgsValidated(t *testing.T) {
	t.Setenv("ECHO_CRASH", "1")
	h := testutil.NewHarness(t, plugin.WithBackoff(time.Minute))
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", nil)
	require.NoError(t, err)
	h.Start(t, testutil.EchoPluginDir(t))
	testutil.Eventually(t, func() bool { return h.Sup.Statuses()[0].State == "backoff" }, 5*time.Second)
	err = h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "echo.say", "workspaceId": p.ID, "args": map[string]any{}}, nil)
	require.ErrorIs(t, err, rpc.ErrInvalidParams)
	assert.ErrorContains(t, err, "args.text: required")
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

func TestViewSlotAcceptedForViewsSection(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t,
		manifestJSON("alpha", `{"sections":[{"id":"alpha","title":"Alpha","views":true}]}`),
		manifestJSON("beta", `{"sections":[{"id":"beta","title":"Beta"}]}`),
	))
	testutil.Eventually(t, func() bool {
		st := h.Sup.Statuses()
		return len(st) == 2 && st[0].State == plugin.StateRunning && st[1].State == plugin.StateRunning
	}, 5*time.Second)
	p := h.CreateWorkspace(t, "demo")
	tree := map[string]any{"type": "empty", "props": map[string]any{"text": "x"}}
	render := func(plugin, slot string) error {
		return h.PluginCall(t, plugin, "ui.render", map[string]any{"workspaceId": p.ID, "slot": slot, "tree": tree})
	}

	require.NoError(t, render("alpha", "alpha.view/page/a"))
	assert.ErrorIs(t, render("beta", "alpha.view/page/a"), rpc.ErrInvalidParams)
	assert.ErrorIs(t, render("beta", "beta.view/page/a"), rpc.ErrInvalidParams)
	assert.ErrorIs(t, render("alpha", "alpha.view/"), rpc.ErrInvalidParams)
}

func TestDropRemovesOneSlot(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t, manifestJSON("alpha", `{"sections":[{"id":"alpha","title":"Alpha","views":true}]}`)))
	testutil.Eventually(t, func() bool {
		st := h.Sup.Statuses()
		return len(st) == 1 && st[0].State == plugin.StateRunning
	}, 5*time.Second)
	p := h.CreateWorkspace(t, "demo")
	c := h.Client(t)
	tree := map[string]any{"type": "empty", "props": map[string]any{"text": "x"}}
	for _, slot := range []string{"alpha.view/a", "alpha.view/b"} {
		require.NoError(t, h.PluginCall(t, "alpha", "ui.render", map[string]any{"workspaceId": p.ID, "slot": slot, "tree": tree}))
	}
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]any{"workspaceId": p.ID, "delta": true}, nil))

	require.NoError(t, h.PluginCall(t, "alpha", "ui.drop", map[string]any{"workspaceId": p.ID, "slot": "alpha.view/a"}))

	for {
		select {
		case n := <-c.Notifications():
			var params struct {
				View map[string]any `json:"view"`
			}
			require.NoError(t, json.Unmarshal(n.Params, &params))
			if params.View["slot"] != "alpha.view/a" || params.View["removed"] != true {
				continue
			}
			var views []internalsdui.SlotView
			require.NoError(t, c.Call(t.Context(), "ui.get", map[string]string{"workspaceId": p.ID}, &views))
			slots := make([]string, 0, len(views))
			for _, v := range views {
				slots = append(slots, v.Slot)
			}
			assert.Contains(t, slots, "alpha.view/b")
			assert.NotContains(t, slots, "alpha.view/a")
			return
		case <-time.After(testutil.Timeout(2 * time.Second)):
			require.FailNow(t, "missing removed update")
		}
	}
}
