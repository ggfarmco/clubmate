package pluginsdk_test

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

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
)

type initResult struct {
	Protocol int `json:"protocol"`
}

func TestSDKInitCanCallCoreBeforeAndAfterReplying(t *testing.T) {
	srv, _ := testutil.NewRPCServer(t)
	coreSide, pluginSide := net.Pipe()
	conn := srv.ServeConn(t.Context(), jsonrpc2.NewPlainObjectStream(coreSide), rpc.Caller{PluginID: "echo"})
	inited := make(chan []pluginsdk.Workspace, 1)
	go func() {
		_ = pluginsdk.RunConn(t.Context(), pluginSide, pluginsdk.Plugin{
			Init: func(ctx context.Context, h *pluginsdk.Host) error {
				ps, err := h.ListWorkspaces(ctx)
				inited <- ps
				return err
			},
		})
	}()
	t.Cleanup(func() { conn.Close() })
	var res initResult
	require.NoError(t, conn.Call(t.Context(), "plugin.initialize", map[string]any{"protocol": 1, "pluginId": "echo"}, &res))
	assert.Equal(t, 1, res.Protocol)
	select {
	case ps := <-inited:
		assert.Empty(t, ps)
	case <-time.After(testutil.Timeout(3 * time.Second)):
		t.Fatal("Init did not reach the core")
	}
}

func TestSDKShutdownEndsRun(t *testing.T) {
	shut := make(chan struct{}, 1)
	done := make(chan error, 1)
	conn := startPlugin(t, pluginsdk.Plugin{
		Shutdown: func(context.Context, *pluginsdk.Host) { shut <- struct{}{} },
	}, done)
	var res json.RawMessage
	require.NoError(t, conn.Call(t.Context(), "plugin.shutdown", nil, &res))
	assert.JSONEq(t, `{}`, string(res))
	select {
	case <-shut:
	case <-time.After(testutil.Timeout(3 * time.Second)):
		t.Fatal("Shutdown not called")
	}
	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(testutil.Timeout(3 * time.Second)):
		t.Fatal("Run did not return")
	}
}

func startPlugin(t *testing.T, p pluginsdk.Plugin, done chan<- error) *jsonrpc2.Conn {
	t.Helper()
	coreSide, pluginSide := net.Pipe()
	conn := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(coreSide), noopHandler{})
	t.Cleanup(func() { conn.Close() })
	go func() {
		err := pluginsdk.RunConn(t.Context(), pluginSide, p)
		if done != nil {
			done <- err
		}
	}()
	return conn
}

type noopHandler struct{}

func (noopHandler) Handle(context.Context, *jsonrpc2.Conn, *jsonrpc2.Request) {}

func TestSDKBusEventsAreOrderedAndMayCallCore(t *testing.T) {
	const n = 50
	seqs := make(chan int64, n)
	h := startWithCore(t, pluginsdk.Plugin{
		BusEvent: func(ctx context.Context, h *pluginsdk.Host, _ string, ev pluginsdk.Event) {
			_, _ = h.ListWorkspaces(ctx)
			seqs <- ev.Seq
		},
	})
	_, err := h.Subscribe(t.Context(), "*", 0)
	require.NoError(t, err)
	for range n {
		_, err := h.Publish(t.Context(), "t.x", nil)
		require.NoError(t, err)
	}
	var last int64
	for range n {
		select {
		case seq := <-seqs:
			assert.Greater(t, seq, last)
			last = seq
		case <-time.After(testutil.Timeout(5 * time.Second)):
			t.Fatal("bus events stalled")
		}
	}
}

func startWithCore(t *testing.T, p pluginsdk.Plugin) *pluginsdk.Host {
	t.Helper()
	srv, _ := testutil.NewRPCServer(t)
	coreSide, pluginSide := net.Pipe()
	conn := srv.ServeConn(t.Context(), jsonrpc2.NewPlainObjectStream(coreSide), rpc.Caller{PluginID: "echo"})
	t.Cleanup(func() { conn.Close() })
	ready := make(chan *pluginsdk.Host, 1)
	p.Init = func(_ context.Context, h *pluginsdk.Host) error {
		ready <- h
		return nil
	}
	go func() { _ = pluginsdk.RunConn(t.Context(), pluginSide, p) }()
	require.NoError(t, conn.Call(t.Context(), "plugin.initialize", map[string]any{"protocol": 1, "pluginId": "echo"}, nil))
	select {
	case h := <-ready:
		return h
	case <-time.After(testutil.Timeout(3 * time.Second)):
		t.Fatal("Init not called")
		return nil
	}
}

func TestSDKRenderSendsDeltaAndFallsBackToFullTree(t *testing.T) {
	var renders []map[string]json.RawMessage
	reject := false
	h := renderHost(t, func(p map[string]json.RawMessage) (any, error) {
		renders = append(renders, p)
		if reject && p["delta"] != nil {
			return nil, &jsonrpc2.Error{Code: -32016, Message: "stale base"}
		}
		return map[string]int{"rev": len(renders)}, nil
	})
	tree := func(text string) json.RawMessage {
		return json.RawMessage(`{"type":"stack","props":{"direction":"vertical"},"children":[{"type":"text","props":{"text":"a line that stays the same"}},{"type":"text","props":{"text":"` + text + `"}}]}`)
	}
	ctx := t.Context()
	_, err := h.RenderJSON(ctx, "prj_1", "a.main", tree("a first line that keeps growing"))
	require.NoError(t, err)
	rev, err := h.RenderJSON(ctx, "prj_1", "a.main", tree("a first line that keeps growing, then more"))
	require.NoError(t, err)
	assert.Equal(t, int64(2), rev)
	assert.Nil(t, renders[1]["tree"])
	assert.JSONEq(t, `1`, string(renders[1]["base"]))
	assert.JSONEq(t, `{"type":"stack","props":{"direction":"vertical"},"children":[{"ref":[0]},{"type":"text","props":{"text":{"append":", then more"}}}]}`, string(renders[1]["delta"]))
	reject = true
	rev, err = h.RenderJSON(ctx, "prj_1", "a.main", tree("a first line that keeps growing, then more and more"))
	require.NoError(t, err)
	assert.Equal(t, int64(4), rev)
	assert.JSONEq(t, string(tree("a first line that keeps growing, then more and more")), string(renders[3]["tree"]))
}

func TestSDKRenderForgetsLeastRecentlyRenderedSlots(t *testing.T) {
	var renders []map[string]json.RawMessage
	h := renderHost(t, func(p map[string]json.RawMessage) (any, error) {
		renders = append(renders, p)
		return map[string]int{"rev": len(renders)}, nil
	})
	tree := json.RawMessage(`{"type":"text","props":{"text":"a line long enough to go as a ref"}}`)
	ctx := t.Context()
	_, err := h.RenderJSON(ctx, "prj_a", "a.main", tree)
	require.NoError(t, err)
	for i := range 64 {
		_, err := h.RenderJSON(ctx, "prj_"+strconv.Itoa(i), "a.main", tree)
		require.NoError(t, err)
	}
	_, err = h.RenderJSON(ctx, "prj_a", "a.main", tree)
	require.NoError(t, err)
	last := renders[len(renders)-1]
	assert.JSONEq(t, string(tree), string(last["tree"]))
	assert.NotContains(t, last, "base")
	assert.NotContains(t, last, "delta")
}

func renderHost(t *testing.T, render func(map[string]json.RawMessage) (any, error)) *pluginsdk.Host {
	t.Helper()
	core := jsonrpc2.HandlerWithError(func(_ context.Context, _ *jsonrpc2.Conn, req *jsonrpc2.Request) (any, error) {
		if req.Method != "ui.render" {
			return nil, nil
		}
		var p map[string]json.RawMessage
		if err := json.Unmarshal(*req.Params, &p); err != nil {
			return nil, err
		}
		return render(p)
	})
	coreSide, pluginSide := net.Pipe()
	conn := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(coreSide), jsonrpc2.AsyncHandler(core))
	t.Cleanup(func() { conn.Close() })
	ready := make(chan *pluginsdk.Host, 1)
	go func() {
		_ = pluginsdk.RunConn(t.Context(), pluginSide, pluginsdk.Plugin{Init: func(_ context.Context, h *pluginsdk.Host) error {
			ready <- h
			return nil
		}})
	}()
	require.NoError(t, conn.Call(t.Context(), "plugin.initialize", map[string]any{"protocol": 1, "pluginId": "echo"}, nil))
	return <-ready
}
