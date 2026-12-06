package rpc_test

import (
	"context"
	"encoding/json"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/plugin"
	"clubmate/internal/rpc"
	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

type screenNote struct {
	Subscription string             `json:"subscription"`
	Frame        internalsdui.Frame `json:"frame"`
}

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

func nextScreenNote(t *testing.T, c *rpc.Client) screenNote {
	t.Helper()
	deadline := time.After(testutil.Timeout(5 * time.Second))
	for {
		select {
		case n := <-c.Notifications():
			if n.Method != "ui.frame" {
				continue
			}
			var note screenNote
			require.NoError(t, json.Unmarshal(n.Params, &note))
			return note
		case <-deadline:
			require.FailNow(t, "no ui.frame")
		}
	}
}

func TestScreenRenderRefusesAForeignRoute(t *testing.T) {
	h, ws := screenHarness(t)
	sub := h.OpenScreen(t, ws, "alpha.list", nil)
	assert.ErrorIs(t, renderScreen(t, h, "beta", ws, sdui.Empty("theirs")), rpc.ErrInvalidParams)
	require.NoError(t, renderScreen(t, h, "alpha", ws, sdui.Empty("ours")))
	first := h.WaitScreen(t, sub, func(f internalsdui.Frame) bool { return len(f.Tree) > 0 })
	assert.Contains(t, string(first.Tree), "ours")
}

func TestOpenForwardsFramesUntilClose(t *testing.T) {
	h, ws := screenHarness(t)
	c := h.Client(t)
	sid := openScreen(t, c, ws)
	require.NoError(t, renderScreen(t, h, "alpha", ws, sdui.VStack(sdui.Text("one"))))
	full := nextScreenNote(t, c)
	assert.Equal(t, sid, full.Subscription)
	assert.Contains(t, string(full.Frame.Tree), "one")
	require.NoError(t, c.Call(t.Context(), "ui.frame.ack", map[string]any{"subscription": sid, "rev": full.Frame.Rev}, nil))
	require.NoError(t, renderScreen(t, h, "alpha", ws, sdui.VStack(sdui.Text("two"))))
	patch := nextScreenNote(t, c)
	assert.Equal(t, full.Frame.Rev, patch.Frame.Base)
	assert.NotEmpty(t, patch.Frame.Ops)
	require.NoError(t, c.Call(t.Context(), "ui.close", map[string]string{"subscription": sid}, nil))
	assert.ErrorIs(t, renderScreen(t, h, "alpha", ws, sdui.Empty("x")), rpc.ErrNotFound)
}

func TestScreenThatFailsToCompileSendsAnErrorFrame(t *testing.T) {
	h, ws := screenHarness(t)
	c := h.Client(t)
	openScreen(t, c, ws)
	assert.ErrorIs(t, renderScreen(t, h, "alpha", ws, sdui.Node{Type: "marquee"}), rpc.ErrInvalidParams)
	assert.Equal(t, "This section could not be shown", nextScreenNote(t, c).Frame.Error)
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

func TestPluginConnectionKeepsMoreThan32Screens(t *testing.T) {
	h, ws := screenHarness(t)
	serverSide, clientSide := net.Pipe()
	server := h.Srv.ServeConn(t.Context(), jsonrpc2.NewPlainObjectStream(serverSide), rpc.Caller{PluginID: "beta"})
	t.Cleanup(func() { server.Close() })
	c := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(clientSide), jsonrpc2.HandlerWithError(func(context.Context, *jsonrpc2.Conn, *jsonrpc2.Request) (any, error) { return nil, nil }))
	t.Cleanup(func() { c.Close() })

	for range 33 {
		require.NoError(t, c.Call(t.Context(), "ui.open", openRequest(ws), nil))
	}
}

func TestSectionNeedsYouIsSetByItsPluginAndPublished(t *testing.T) {
	h, ws := screenHarness(t)
	c := h.Client(t)
	plugin := func(id string) *jsonrpc2.Conn {
		serverSide, clientSide := net.Pipe()
		server := h.Srv.ServeConn(context.Background(), jsonrpc2.NewPlainObjectStream(serverSide), rpc.Caller{PluginID: id})
		client := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(clientSide), jsonrpc2.HandlerWithError(func(context.Context, *jsonrpc2.Conn, *jsonrpc2.Request) (any, error) { return nil, nil }))
		t.Cleanup(func() { client.Close(); server.Close() })
		return client
	}
	alpha, beta := plugin("alpha"), plugin("beta")
	set := func(conn *jsonrpc2.Conn, count int) error {
		return conn.Call(t.Context(), "ui.needs.set", map[string]any{"workspaceId": ws, "section": "alpha", "count": count}, nil)
	}
	needs := func() map[string]int {
		var got map[string]int
		require.NoError(t, c.Call(t.Context(), "ui.state.needs", map[string]string{"workspaceId": ws}, &got))
		return got
	}

	assert.EqualValues(t, -32602, rpcCode(t, set(beta, 1)))
	require.NoError(t, set(alpha, 2))
	require.NoError(t, set(alpha, 2))
	assert.Equal(t, map[string]int{"alpha": 2}, needs())
	events := testutil.WaitEvents(t, h.Bus, "ui.needs", func(e []bus.Event) bool { return len(e) > 0 })
	require.Len(t, events, 1)
	assert.JSONEq(t, `{"workspace":"`+ws+`","section":"alpha","count":2}`, string(events[0].Payload))

	require.NoError(t, alpha.Close())
	testutil.Eventually(t, func() bool { return len(needs()) == 0 }, testutil.Timeout(5*time.Second))
}
