package pluginsdk_test

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/plugin"
	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const pageSlot = "board.view/page/card"

type renderTap struct {
	io.ReadWriteCloser
	last atomic.Pointer[[]byte]
}

func (r *renderTap) Write(p []byte) (int, error) {
	raw := append([]byte(nil), p...)
	r.last.Store(&raw)
	return r.ReadWriteCloser.Write(p)
}

func inProcessHost(t *testing.T, h *testutil.PluginHarness, pluginID string) (*pluginsdk.Host, *renderTap) {
	t.Helper()
	coreSide, pluginSide := net.Pipe()
	conn := h.Srv.ServeConn(t.Context(), jsonrpc2.NewPlainObjectStream(coreSide), rpc.Caller{PluginID: pluginID})
	t.Cleanup(func() { conn.Close() })
	tap := &renderTap{ReadWriteCloser: pluginSide}
	ready := make(chan *pluginsdk.Host, 1)
	go func() {
		_ = pluginsdk.RunConn(t.Context(), tap, pluginsdk.Plugin{Init: func(_ context.Context, host *pluginsdk.Host) error {
			ready <- host
			return nil
		}})
	}()
	require.NoError(t, conn.Call(t.Context(), "plugin.initialize", map[string]any{"protocol": 1, "pluginId": pluginID}, nil))
	return <-ready, tap
}

func TestRouteReachesAViewSlot(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t, `{"id":"board","name":"Board","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"sections":[{"id":"board","title":"Board","views":true}]}}`))
	testutil.Eventually(t, func() bool {
		st := h.Sup.Statuses()
		return len(st) == 1 && st[0].State == plugin.StateRunning
	}, 5*time.Second)
	ws := h.CreateWorkspace(t, "demo").ID
	host, tap := inProcessHost(t, h, "board")
	page := func(state string) sdui.Node {
		return sdui.VStack(
			sdui.Text("a line of the page that stays the same while the card goes along its route"),
			sdui.Route("route", []sdui.RouteStep{{ID: "dev", Label: "Developer", State: state}, {ID: "qa", Label: "QA", State: sdui.StepAhead, Back: "↩ back to Developer, cap 3"}}),
		)
	}
	shown := func() (rows []sdui.Item, newer sdui.NewerNode, steps []sdui.RouteStep) {
		n, ok := h.SlotNode(t, ws, pageSlot, func(sdui.Node) bool { return true })
		require.True(t, ok)
		route := n.Children[1]
		assert.Equal(t, "list", route.Type)
		assert.Equal(t, "route", route.ID)
		decode(t, route.Props["items"], &rows)
		decode(t, route.Props[sdui.NewerProp], &newer)
		decode(t, newer.Props["steps"], &steps)
		return rows, newer, steps
	}

	_, err := host.Render(t.Context(), ws, pageSlot, page(sdui.StepHere))
	require.NoError(t, err)
	rows, newer, steps := shown()
	assert.Equal(t, "route", newer.Type)
	assert.Equal(t, sdui.StepHere, steps[0].State)
	assert.Equal(t, "here", rows[0].Detail)

	_, err = host.Render(t.Context(), ws, pageSlot, page(sdui.StepDone))
	require.NoError(t, err)
	assert.Contains(t, string(*tap.last.Load()), `"delta":`)
	rows, _, steps = shown()
	assert.Equal(t, sdui.StepDone, steps[0].State)
	assert.Equal(t, sdui.StepAhead, steps[1].State)
	assert.Equal(t, "done", rows[0].Detail)
}

func decode(t *testing.T, v, out any) {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, out))
}
