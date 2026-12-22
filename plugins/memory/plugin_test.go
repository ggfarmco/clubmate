package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
)

func TestPluginServesAgentsAndTheUserThroughTheCore(t *testing.T) {
	repo := newRepo(t)
	sessions, err := json.Marshal([]map[string]string{{"id": "agt_0123456789abcdef", "worktree": repo}})
	require.NoError(t, err)
	agents := `{"id":"agents","name":"Agents","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"agents.sessions","title":"Sessions","hidden":true,"agent":true}]},"echoResults":{"agents.sessions":` + string(sessions) + `}}`
	h := testutil.NewPluginHarness(t, testutil.BuildPluginDir(t, "clubmate/plugins/memory", "plugins/memory/plugin.json"), testutil.EchoPluginDirAs(t, agents))
	testutil.WaitEvents(t, h.Bus, "memory.ready", func(events []bus.Event) bool { return len(events) > 0 })
	ws, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{repo})
	require.NoError(t, err)
	run := func(id, caller string, args any, out any) error {
		return h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": id, "workspaceId": ws.ID, "args": args, "agent": caller != "", "caller": caller}, out)
	}
	testutil.Eventually(t, func() bool { return run(cmdid.AgentsSessions, "", map[string]any{}, nil) == nil }, 10*time.Second)

	require.NoError(t, run(cmdid.MemoryEngine, "", map[string]any{"engine": "plugin", "in": "demo"}, nil))
	require.NoError(t, run(cmdid.MemoryWrite, "agt_0123456789abcdef", writeArgsFor("core-fact", "", "Fact through the core"), nil))
	var out searchOut
	require.NoError(t, run(cmdid.MemorySearch, "", map[string]any{"query": "core"}, &out))
	require.Len(t, out.Hits, 1)
	assert.Equal(t, "repo:"+repo, out.Hits[0].Scope)
	require.Error(t, run(cmdid.MemoryEngine, "agt_0123456789abcdef", map[string]any{"engine": "files", "in": "demo"}, nil))
	var eng engineOut
	require.NoError(t, h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": cmdid.MemoryEngine, "args": map[string]any{"in": ws.ID}}, &eng))
	require.Len(t, eng.Workspaces, 1)
	assert.Equal(t, enginePlugin, eng.Workspaces[0].Engine)
}
