package rpc_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/plugin"
	"clubmate/internal/rpc"
	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

func screenHarness(t *testing.T) (*testutil.PluginHarness, string) {
	t.Helper()
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t,
		manifestJSON("alpha", `{"sections":[{"id":"alpha","title":"Alpha"}],"screens":[{"id":"alpha.list"}]}`),
		manifestJSON("beta", `{"sections":[{"id":"beta","title":"Beta"}]}`),
	))
	return h, h.CreateWorkspace(t, "demo").ID
}

func openRequest(workspaceID string) map[string]any {
	return map[string]any{"workspaceId": workspaceID, "route": "alpha.list", "env": sdui.Env{Idiom: "desktop", Width: "regular", Input: "pointer"}}
}

func openScreen(t *testing.T, c *rpc.Client, workspaceID string) string {
	t.Helper()
	var sub struct {
		Subscription string `json:"subscription"`
	}
	require.NoError(t, c.Call(t.Context(), "ui.open", openRequest(workspaceID), &sub))
	return sub.Subscription
}

func renderScreen(t *testing.T, h *testutil.PluginHarness, plugin, workspaceID string, tree sdui.Node) error {
	t.Helper()
	return h.PluginCall(t, plugin, "ui.screen.render", map[string]any{"workspaceId": workspaceID, "route": "alpha.list", "screen": sdui.Screen{Tree: tree}})
}

func TestScreenRenderRefusesAForeignRoute(t *testing.T) {
	h, ws := screenHarness(t)
	sub := h.OpenScreen(t, ws, "alpha.list", nil)
	assert.ErrorIs(t, renderScreen(t, h, "beta", ws, sdui.Empty("theirs")), rpc.ErrInvalidParams)
	require.NoError(t, renderScreen(t, h, "alpha", ws, sdui.Empty("ours")))
	first := h.WaitScreen(t, sub, func(f internalsdui.Frame) bool { return len(f.Tree) > 0 })
	assert.Contains(t, string(first.Tree), "ours")
}

func TestConnectionKeepsAtMost32Screens(t *testing.T) {
	h := testutil.NewHarness(t, plugin.WithEnv("ECHO_SCREEN=alpha.list", "ECHO_SCREEN_ROWS=1"))
	h.Start(t, testutil.EchoPluginDirAs(t, manifestJSON("alpha", `{"sections":[{"id":"alpha","title":"Alpha"}],"screens":[{"id":"alpha.list"}]}`)))
	ws, other := h.CreateWorkspace(t, "demo").ID, h.CreateWorkspace(t, "other").ID
	c := h.Client(t)
	for range 32 {
		openScreen(t, c, ws)
	}
	testutil.WaitEvents(t, h.Bus, "echo.rendered", func(events []bus.Event) bool { return len(events) == 1 })
	assert.ErrorIs(t, c.Call(t.Context(), "ui.open", openRequest(other), nil), rpc.ErrInvalidParams)
	testutil.Never(t, func() bool {
		events, err := h.Bus.Read(t.Context(), "echo.rendered", 0, 10)
		return err != nil || len(events) > 1
	}, 300*time.Millisecond)
}

func TestOpenTakesAtMost64Windows(t *testing.T) {
	h, ws := screenHarness(t)
	c := h.Client(t)
	open := func(n int) error {
		windows := map[string]internalsdui.Window{}
		for i := range n {
			windows[strconv.Itoa(i)] = internalsdui.Window{Tail: true}
		}
		req := openRequest(ws)
		req["windows"] = windows
		return c.Call(t.Context(), "ui.open", req, nil)
	}
	require.NoError(t, open(64))
	assert.ErrorIs(t, open(65), rpc.ErrInvalidParams)
}
