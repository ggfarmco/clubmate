package main_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"

	"github.com/stretchr/testify/require"
)

func findPageAction(t *testing.T, data json.RawMessage, name string) sdui.Action {
	t.Helper()
	type node struct {
		On       map[string]sdui.Action
		Children []node
	}
	var tree node
	require.NoError(t, json.Unmarshal(data, &tree))
	var find func(node) (sdui.Action, bool)
	find = func(n node) (sdui.Action, bool) {
		for _, a := range n.On {
			if a.Action == name || a.Route == name {
				return a, true
			}
		}
		for _, c := range n.Children {
			if a, ok := find(c); ok {
				return a, true
			}
		}
		return sdui.Action{}, false
	}
	a, ok := find(tree)
	require.True(t, ok, "no %s on %s", name, data)
	return a
}

func TestGateRoutesKeepTheirTargets(t *testing.T) {
	g := startGate(t)
	gate := g.f.gates(t, g.workspace)[0]
	var other gateListed
	require.NoError(t, g.f.run(t, g.workspace, "agents.gate-add", map[string]any{"repo": g.repo, "into": "release/*"}, &other))
	writeGraph(t, g.repo, "route-proof", `{"title":"Test","nodes":[{"id":"check","role":"Check","start":true,"prompt":"Check","outcomes":["done"],"end":["done"]}]}`)
	writeGraph(t, g.repo, "route-other", `{"title":"Other","nodes":[{"id":"other","role":"Other","start":true,"prompt":"Other","outcomes":["done"],"end":["done"]}]}`)
	mac, pad := g.f.h.ScreenClient(t), g.f.h.ScreenClient(t)
	ctx := t.Context()
	regular, err := mac.Open(ctx, g.workspace, "agents.graphs.page", sdui.Params{"graph": "graph:route-proof"})
	require.NoError(t, err)
	require.Equal(t, "route-proof", findPageAction(t, regular.Tree(), "run").Value.(map[string]any)["graph"])
	second, err := pad.Open(ctx, g.workspace, "agents.graphs.page", sdui.Params{"graph": "graph:route-other"})
	require.NoError(t, err)
	require.Equal(t, "route-other", findPageAction(t, second.Tree(), "run").Value.(map[string]any)["graph"])
	started, err := regular.Act(ctx, "graph:route-proof/run", "run", map[string]string{"graph": "route-proof", "input": "from Mac"})
	require.NoError(t, err)
	require.True(t, started.OK, "%+v", started)
	require.Equal(t, "route-proof", started.Nav.Push.Params["graph"])
	require.NotEmpty(t, started.Nav.Push.Params["run"])
	run, err := mac.Open(ctx, g.workspace, started.Nav.Push.Route, started.Nav.Push.Params)
	require.NoError(t, err)
	require.Contains(t, string(run.Tree()), "from Mac")
	require.Equal(t, "route-other", findPageAction(t, second.Tree(), "run").Value.(map[string]any)["graph"])
	edit, err := mac.Open(ctx, g.workspace, "agents.gates.edit", sdui.Params{"gate": gate.ID})
	require.NoError(t, err)
	page, err := pad.Open(ctx, g.workspace, "agents.gates.page", sdui.Params{"gate": other.ID})
	require.NoError(t, err)
	open := findPageAction(t, page.Tree(), "agents.graphs.page")
	require.Equal(t, sdui.DoPush, open.Do)
	require.Equal(t, other.ID, open.Params["gate"])
	require.Equal(t, other.Graph, open.Params["graph"])
	graph, err := pad.Open(ctx, g.workspace, open.Route, sdui.Params{"graph": other.Graph, "gate": other.ID})
	require.NoError(t, err)
	require.Contains(t, string(graph.Tree()), other.Graph)
	save := findPageAction(t, edit.Tree(), "gateSave").Value.(map[string]any)
	require.NotEmpty(t, save["seen"])
	save["rounds"], save["graph"], save["into"], save["test"], save["paused"] = "6", gate.Graph, gate.Into, "", true
	got, err := edit.Act(ctx, "gateSheet", "gateSave", save)
	require.NoError(t, err)
	require.True(t, got.OK, "%+v", got)
	require.Equal(t, gate.ID, got.Nav.Replace.Params["gate"])
	for _, g := range g.f.gates(t, g.workspace) {
		if g.ID == gate.ID {
			require.Equal(t, 6, g.Rounds)
			require.True(t, g.Paused)
		} else {
			require.Equal(t, other.Rounds, g.Rounds)
			require.False(t, g.Paused)
		}
	}
	save["rounds"] = "7"
	stale, err := edit.Act(ctx, "gateSheet", "gateSave", save)
	require.True(t, err != nil || !stale.OK)
	for _, route := range []string{"agents.graphs.list", "agents.gates.list", "agents.times.page", "agents.away.page", "agents.gates.edit", "agents.settings"} {
		ws := g.workspace
		if route == "agents.settings" {
			ws = ""
		}
		s, err := mac.Open(ctx, ws, route, nil)
		require.NoError(t, err, route)
		require.NotEmpty(t, s.Tree())
	}
}

func TestGateFormRejectsUnseenGraphAndInvalidConditions(t *testing.T) {
	g := startGate(t)
	ctx := t.Context()
	a, b := newRepo(t), newRepo(t)
	raw, err := os.ReadFile("graphs/builtin/opus-review.json")
	require.NoError(t, err)
	local := strings.Replace(string(raw), "Opus review", "Local B reviewer", 1)
	writeGraph(t, b, "opus-review", local)
	w, err := g.f.h.Svc.CreateWorkspace(ctx, "two", []string{a, b})
	require.NoError(t, err)
	g.f.subscribe(t, w.ID)
	c := g.f.h.ScreenClient(t)
	page, err := c.Open(ctx, w.ID, "agents.gates.edit", nil)
	require.NoError(t, err)
	testutil.Eventually(t, func() bool { return strings.Contains(string(page.Tree()), "Local B reviewer") }, 5*time.Second)
	submit := func(extra map[string]any, ok bool) {
		f := findPageAction(t, page.Tree(), "gateSave").Value.(map[string]any)
		for k, v := range map[string]any{"repo": b, "graph": "opus-review", "rounds": "3", "holds": "land", "into": "default", "test": ""} {
			f[k] = v
		}
		for k, v := range extra {
			f[k] = v
		}
		res, err := page.Act(ctx, "gateSheet", "gateSave", f)
		if ok {
			require.NoError(t, err)
			require.True(t, res.OK, "%+v", res)
		} else {
			require.True(t, err != nil || !res.OK)
		}
	}
	before := g.f.gates(t, w.ID)
	submit(nil, false)
	submit(map[string]any{"graph1": "opus-review", "holds": "turn", "top": false, "child": false, "afk": false, "wrote": "none"}, false)
	submit(map[string]any{"graph1": "opus-review", "holds": "tool", "call": "custom", "tool": "Edit", "how": "starts", "text": "deploy"}, false)
	writeGraph(t, b, "opus-review", strings.Replace(local, "Local B reviewer", "Changed reviewer", 1))
	submit(map[string]any{"graph1": "opus-review"}, false)
	require.Equal(t, before, g.f.gates(t, w.ID))
	writeGraph(t, b, "opus-review", local)
	submit(map[string]any{"graph1": "opus-review"}, true)
	after := g.f.gates(t, w.ID)
	require.Len(t, after, len(before)+1)
	found := false
	for _, gate := range after {
		if gate.Repo == b {
			found = true
			require.Equal(t, gate.Hash, gate.Pin)
			require.NotEmpty(t, gate.Pin)
		}
	}
	require.True(t, found)
	submit(map[string]any{"graph1": "opus-review", "holds": "tool", "call": "custom", "tool": "Edit", "otherHow": "contains", "text": "deploy"}, true)
	submit(map[string]any{"graph1": "opus-review", "holds": "turn", "top": true, "child": false, "afk": false, "wrote": "none"}, true)
}

func TestTimesWithFinishedTurns(t *testing.T) {
	f := start(t, nil)
	ws := f.workspace(t, newRepo(t))
	sid := f.doneSession(t, ws)
	for _, env := range []sdui.Env{
		{Idiom: "desktop", Width: "regular", Input: "pointer"},
		{Idiom: "phone", Width: "compact", Input: "touch"},
		{Idiom: "pad", Width: "regular", Input: "touch"},
	} {
		client := f.h.ScreenClient(t)
		client.Env = env
		for _, params := range []sdui.Params{nil, {"day": "30"}, {"session": sid}} {
			page, err := client.Open(t.Context(), ws, "agents.times.page", params)
			require.NoError(t, err)
			page.Wait(t, shows(`"type":"timebar"`))
			var meta sdui.ScreenMeta
			page.Look(func(w *testutil.ScreenWindow) { require.NoError(t, json.Unmarshal(w.Meta, &meta)) })
			require.Equal(t, "Time and tokens", meta.Title)
		}
	}
}
