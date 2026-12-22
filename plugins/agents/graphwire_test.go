package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

type graphRun struct {
	ID    string `json:"id"`
	Nodes []struct {
		ID      string `json:"id"`
		Session string `json:"session"`
		Status  string `json:"status"`
		Last    *struct {
			Status string `json:"status"`
			Reason string `json:"reason"`
			Output string `json:"output"`
		} `json:"last"`
	} `json:"nodes"`
}

func seedRow(t *testing.T, h *testutil.PluginHarness, plugin, key string, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	require.NoError(t, h.KV.Set(t.Context(), plugin, key, raw))
}

func TestGraphRunLinksItsSessions(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".clubmate", "graphs"), 0o755))
	write(t, filepath.Join(repo, ".clubmate", "graphs", "solo.json"), `{"title":"Solo","nodes":[{"id":"one","role":"One","start":true,"prompt":"done"}]}`)
	f := start(t, map[string]any{"prompt": []map[string]any{{"echo": true}}})
	workspace := f.workspace(t, repo)
	testutil.Eventually(t, func() bool { return f.run(t, workspace, "agents.graph-list", map[string]any{}, nil) == nil }, restartWait)
	var run graphRun
	require.NoError(t, f.run(t, workspace, "agents.graph-run", map[string]any{"graph": "solo"}, &run))
	assert.Regexp(t, `^gr_`, run.ID)
	require.Len(t, run.Nodes, 1)
	var sessions []struct {
		ID  string `json:"id"`
		Run *struct {
			ID string `json:"id"`
		} `json:"run"`
	}
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &sessions))
	i := slices.IndexFunc(sessions, func(s struct {
		ID  string `json:"id"`
		Run *struct {
			ID string `json:"id"`
		} `json:"run"`
	}) bool {
		return s.ID == run.Nodes[0].Session
	})
	require.GreaterOrEqual(t, i, 0)
	assert.Equal(t, run.ID, sessions[i].Run.ID)
}

func TestTriggerFlowFromStoredRun(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"echo": true}}}, testutil.BuildPluginDir(t, "clubmate/plugins/triggers", "plugins/triggers/plugin.json"))
	workspace := f.workspace(t, newRepo(t))
	one, two := f.newSession(t, workspace), f.newSession(t, workspace)
	const run, edge = "gr_0123456789abcdef", "tr_0123456789abcdef"
	seedRow(t, f.h, "agents", "graph/run/"+workspace+"/"+run, map[string]any{
		"id": run, "graph": "pair", "title": "Pair", "workspace": workspace, "status": "running", "maxTurns": 10, "startedAt": time.Now(),
		"nodes": []any{map[string]any{"id": "one", "role": "One", "start": true, "session": one}, map[string]any{"id": "two", "role": "Two", "session": two}},
		"edges": []any{map[string]any{"from": "one", "to": "two", "on": "done", "trigger": edge}},
	})
	seedRow(t, f.h, "triggers", "trigger/"+workspace+"/"+edge, map[string]any{
		"id": edge, "name": "Pair: One done → Two", "workspace": workspace, "on": "agents.turn", "match": map[string]any{"session": one, "status": "done"},
		"command": "agents.prompt", "args": map[string]any{"session": two, "text": "your turn"}, "enabled": true, "run": run, "runTitle": "Pair",
	})
	require.NoError(t, f.h.Sup.Restart("agents"))
	require.NoError(t, f.h.Sup.Restart("triggers"))
	testutil.Eventually(t, func() bool {
		return f.run(t, workspace, "agents.graph-show", map[string]any{"id": run}, nil) == nil && f.run(t, workspace, "triggers.show", map[string]any{"id": edge}, nil) == nil
	}, restartWait)
	testutil.Eventually(t, func() bool {
		f.h.Event(t, workspace, "triggers.sidebar", "triggers", "select", edge)
		return strings.Contains(f.slotTree(t, workspace, "triggers.main"), edge+"/caption")
	}, wait)
	f.prompt(t, workspace, one, "done")
	f.waitStatus(t, workspace, two, "done")
	require.NoError(t, f.run(t, workspace, "agents.graph-stop", map[string]any{"id": run}, nil))
	var listed struct {
		Triggers []struct {
			ID string `json:"id"`
		} `json:"triggers"`
	}
	require.NoError(t, f.run(t, workspace, "triggers.list", map[string]any{}, &listed))
	assert.Empty(t, listed.Triggers)
}
