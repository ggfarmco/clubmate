package main_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

func TestTerminalRootSurvivesRestart(t *testing.T) {
	h := newHarness(t)
	p := h.CreateWorkspace(t, "demo")
	require.NoError(t, h.Svc.CheckTransitions(t.Context()))
	made := newTerminal(t, h, p.ID, nil)
	run(t, h, p.ID, "terminals.rename", map[string]any{"id": made.ID, "title": "dev server"}, nil)
	for _, command := range []string{"terminals.rename", "terminals.restart"} {
		params := map[string]any{"id": command, "workspaceId": p.ID, "caller": "agt_x", "args": map[string]any{"id": made.ID, "title": "x"}}
		require.ErrorContains(t, h.Client(t).Call(t.Context(), "command.run", params, nil), "user-only")
	}
	before := instances(t, h, p.ID)

	require.NoError(t, h.Sup.Restart("terminals"))
	testutil.WaitEvents(t, h.Bus, "terminals.ready", func(ev []bus.Event) bool { return len(ev) == 2 })

	after := instances(t, h, p.ID)
	require.Len(t, after, 1)
	assert.Equal(t, "dev server", after[0].Title)
	assert.Equal(t, before, after)
}

type created struct {
	Session string `json:"session"`
	ID      string `json:"id"`
}

type terminal struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Root     string `json:"root"`
	Session  string `json:"session"`
	Exited   bool   `json:"exited"`
	LastUsed int64  `json:"lastUsed"`
	Caller   string `json:"caller"`
}

func run(t *testing.T, h *testutil.PluginHarness, workspaceID, command string, args map[string]any, out any) {
	t.Helper()
	require.NoError(t, h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": command, "workspaceId": workspaceID, "args": args}, out))
}

func newTerminal(t *testing.T, h *testutil.PluginHarness, workspaceID string, args map[string]any) created {
	t.Helper()
	h.WaitSlot(t, workspaceID, "terminals.sidebar", func(sdui.Node) bool { return true })
	var out created
	run(t, h, workspaceID, "terminals.new", args, &out)
	return out
}

func instances(t *testing.T, h *testutil.PluginHarness, workspaceID string) []terminal {
	t.Helper()
	var out []terminal
	run(t, h, workspaceID, "terminals.instances", nil, &out)
	return out
}

func newHarness(t *testing.T, dirs ...string) *testutil.PluginHarness {
	t.Helper()
	return testutil.NewPluginHarness(t, append([]string{testutil.BuildPluginDir(t, "clubmate/plugins/terminals", "plugins/terminals/plugin.json")}, dirs...)...)
}
