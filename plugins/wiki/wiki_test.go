package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/plugin"
	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

type pluginEnv struct {
	h    *testutil.PluginHarness
	ws   string
	repo string
	t    *testing.T
}

func newPluginEnv(t *testing.T) pluginEnv {
	t.Helper()
	t.Setenv("CLUBMATE_WIKI_DIR", tempDir(t))
	repo := newRepo(t)
	sessions, err := json.Marshal([]map[string]string{{"id": "agt_1", "title": "Fix SDUI", "worktree": repo}})
	require.NoError(t, err)
	agents := `{"id":"agents","name":"Agents","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"agents.sessions","title":"Sessions","hidden":true}]},"echoResults":{"agents.sessions":` + string(sessions) + `}}`
	others := []string{`{"id":"metrics","name":"Metrics","version":"0.1.0","protocol":1,"command":["echo"]}`, `{"id":"other","name":"Other","version":"0.1.0","protocol":1,"command":["echo"]}`}
	h := testutil.NewPluginHarness(t, testutil.BuildPluginDir(t, "clubmate/plugins/wiki", "plugins/wiki/plugin.json"), testutil.EchoPluginDirAs(t, append(others, agents)...))
	testutil.WaitEvents(t, h.Bus, "wiki.ready", func(events []bus.Event) bool { return len(events) > 0 })
	ws, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{repo})
	require.NoError(t, err)
	e := pluginEnv{h: h, ws: ws.ID, repo: repo, t: t}
	testutil.Eventually(t, func() bool { return e.run("agents.sessions", "", map[string]any{}, nil) == nil }, 10*time.Second)
	return e
}

func (e pluginEnv) run(id, caller string, args map[string]any, out any) error {
	return e.runIn(e.ws, id, caller, args, out)
}

func (e pluginEnv) runIn(ws, id, caller string, args map[string]any, out any) error {
	return e.h.Client(e.t).Call(e.t.Context(), "command.run", map[string]any{"id": id, "workspaceId": ws, "args": args, "agent": caller != "", "caller": caller}, out)
}

func TestDeleteIsDestructive(t *testing.T) {
	data, err := os.ReadFile("plugin.json")
	require.NoError(t, err)
	var m plugin.Manifest
	require.NoError(t, json.Unmarshal(data, &m))

	seen := 0
	for _, c := range m.Contributes.Commands {
		if strings.HasPrefix(c.ID, "wiki.") {
			seen++
			assert.Equal(t, c.ID == "wiki.delete", c.Destructive, c.ID)
		}
	}
	assert.Equal(t, 10, seen)
}

func TestUIEventGuards(t *testing.T) {
	e := newPluginEnv(t)
	require.NoError(t, e.run("wiki.write", "", map[string]any{"page": "a.md", "content": "# A\n", "summary": "x"}, nil))
	event := func(node, action string, value any, agent bool) error {
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		return e.h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": e.ws, "slot": mainSlot, "nodeId": node, "action": action, "value": json.RawMessage(raw), "agent": agent}, nil)
	}

	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.ws}, nil))
	e.h.WaitSlot(t, e.ws, sidebarSlot, func(n sdui.Node) bool {
		_, ok := findNode(n, newNode)
		return ok
	})
	e.h.WaitSlot(t, e.ws, mainSlot, func(n sdui.Node) bool {
		_, ok := findNode(n, docNode)
		return ok
	})

	for _, node := range []string{newNode, restoreNode} {
		err := event(node, node, nil, true)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "not for agents")
	}
	raw, err := json.Marshal(nil)
	require.NoError(t, err)
	err = e.h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": e.ws, "slot": mainSlot, "nodeId": newNode, "action": "new", "value": json.RawMessage(raw), "caller": "agt_1"}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not for agents")
	var list struct {
		Pages []map[string]any `json:"pages"`
	}
	require.NoError(t, e.run("wiki.list", "", map[string]any{}, &list))
	assert.Len(t, list.Pages, 1)

	err = event(docNode, "openFile", "/etc/hosts", true)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not for agents")
	err = event(docNode, "openFile", "/etc/hosts", false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not in workspace")
}

func (e pluginEnv) slotHas(slot, text string, want bool) {
	e.h.WaitSlot(e.t, e.ws, slot, func(n sdui.Node) bool {
		raw, err := json.Marshal(n)
		return err == nil && strings.Contains(string(raw), text) == want
	})
}

func TestNewToYouClearsWhenOpened(t *testing.T) {
	e := newPluginEnv(t)
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.ws}, nil))
	e.slotHas(mainSlot, "No wiki pages yet", true)
	require.NoError(t, e.run("wiki.write", "", map[string]any{"page": "a.md", "content": "# A\n", "summary": "x"}, nil))
	e.h.Event(t, e.ws, sidebarSlot, pagesNode, "select", "app/a.md")

	require.NoError(t, e.run("wiki.write", "agt_1", map[string]any{"page": "b.md", "content": "# Bee\n", "summary": "x"}, nil))
	e.slotHas(sidebarSlot, `"id":"new:app/b.md"`, true)

	e.h.Event(t, e.ws, sidebarSlot, pagesNode, "select", "app/b.md")
	e.slotHas(sidebarSlot, `"id":"new:app/b.md"`, false)
}

func (e pluginEnv) report(plugin string, args map[string]any) (string, error) {
	var out reportOut
	err := e.h.PluginCallResult(e.t, plugin, "command.run", map[string]any{"id": "wiki.write-report", "workspaceId": e.ws, "args": args}, &out)
	return out.ID, err
}

func TestAnAgentIsNoReporter(t *testing.T) {
	assert.True(t, byReporter(pluginsdk.CommandRun{Via: reporter}))
	assert.False(t, byReporter(pluginsdk.CommandRun{Via: reporter, Agent: true}))
	assert.False(t, byReporter(pluginsdk.CommandRun{Via: reporter, Caller: "agt_1"}))
}

func TestReportPageBelongsToItsPlugin(t *testing.T) {
	e := newPluginEnv(t)
	dir := filepath.Join(os.Getenv("CLUBMATE_WIKI_DIR"), "app")
	require.NoError(t, e.run("wiki.write", "", map[string]any{"page": "own.md", "content": "# Own\n", "summary": "x"}, nil))
	page := map[string]any{"path": "speed.md", "text": "# Speed\n\none\n", "summary": "Still slow: input"}

	_, err := e.report("other", page)
	require.ErrorContains(t, err, "only Clubmate's own reports")
	require.ErrorContains(t, e.run("wiki.write-report", "", page, nil), "only Clubmate's own reports")
	_, err = e.report("metrics", map[string]any{"path": "own.md", "text": "# Speed\n", "summary": "x"})
	require.ErrorContains(t, err, "another page is already there")
	id, err := e.report("metrics", page)
	require.NoError(t, err)
	assert.Equal(t, "app/speed.md", id)

	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.ws}, nil))
	e.slotHas(sidebarSlot, `"label":"Speed"`, true)
	e.slotHas(mainSlot, `"title":"Own"`, true)
	e.slotHas(sidebarSlot, newPrefix, false)
	e.h.Event(t, e.ws, sidebarSlot, pagesNode, "select", id)
	head := e.h.WaitSlot(t, e.ws, mainSlot, func(n sdui.Node) bool {
		h, ok := findNode(n, headerNode)
		return ok && h.Props["title"] == "Speed"
	})
	assert.Contains(t, head.Children[0].Props["meta"], "Updated daily by Clubmate · ")
	for node, shown := range map[string]bool{editNode: false, deleteNode: false, historyNode: true, copyNode: true, revealNode: true} {
		_, ok := findNode(head, node)
		assert.Equal(t, shown, ok, node)
	}

	writeFile(t, filepath.Join(dir, "speed.md"), "# Speed\n\nby hand\n")
	for _, caller := range []string{"", "agt_1"} {
		for _, name := range []string{"speed.md", "SPEED.md"} {
			require.ErrorContains(t, e.run("wiki.write", caller, map[string]any{"page": name, "content": "# X\n", "summary": "x"}, nil), errReport.Error(), name)
		}
	}
	require.ErrorContains(t, e.run("wiki.delete", "", map[string]any{"page": "SPEED.md"}, nil), errReport.Error())
	event := func(slot, node, action string, value any) error {
		return e.h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": e.ws, "slot": slot, "nodeId": node, "action": action, "value": value}, nil)
	}
	require.ErrorContains(t, event(mainSlot, editNode, "edit", nil), errReport.Error())
	require.ErrorContains(t, event(mainSlot, deleteNode, "delete", nil), errReport.Error())
	require.NoError(t, event(mainSlot, historyNode, "history", nil))
	history := e.h.WaitSlot(t, e.ws, mainSlot, func(n sdui.Node) bool {
		_, ok := findNode(n, changesNode)
		return ok
	})
	_, ok := findNode(history, restoreNode)
	assert.False(t, ok)
	require.NoError(t, event(mainSlot, changesNode, "select", git(t, dir, "log", "-1", "--skip=1", "--format=%H", "--", "speed.md")))
	require.ErrorContains(t, event(mainSlot, restoreNode, "restore", nil), errReport.Error())
	text, err := os.ReadFile(filepath.Join(dir, "speed.md"))
	require.NoError(t, err)
	assert.Equal(t, "# Speed\n\nby hand\n", string(text))

	again, err := e.report("metrics", map[string]any{"id": id, "text": "# Speed\n\ntwo\n", "summary": "No clear change"})
	require.NoError(t, err)
	assert.Equal(t, id, again)
	assert.Equal(t, "Clubmate|speed.md: No clear change\nyou|speed.md: edited\nClubmate|speed.md: Still slow: input", git(t, dir, "log", "--format=%an|%s", "--", "speed.md"))

	require.NoError(t, e.h.PluginCallResult(t, "metrics", "command.run", map[string]any{"id": "wiki.end-report", "workspaceId": e.ws, "args": map[string]any{"id": id}}, nil))
	require.NoError(t, e.run("wiki.delete", "", map[string]any{"page": "speed.md"}, nil))
}
