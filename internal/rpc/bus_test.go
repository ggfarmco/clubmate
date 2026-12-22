package rpc_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/internal/workspace"
)

func TestRPCBusClosedNotifiesSubscriber(t *testing.T) {
	c, b := startServerWithBus(t)
	var sub struct {
		Subscription string `json:"subscription"`
	}
	require.NoError(t, c.Call(t.Context(), "bus.subscribe", map[string]any{"pattern": "*"}, &sub))
	require.NoError(t, b.Close())
	n := recvNotification(t, c)
	assert.Equal(t, "bus.closed", n.Method)
	assert.JSONEq(t, `{"subscription":"`+sub.Subscription+`","error":"bus closed"}`, string(n.Params))
}

func TestRPCBusUnsubscribeStopsDelivery(t *testing.T) {
	c := startServer(t)
	var sub struct {
		Subscription string `json:"subscription"`
	}
	require.NoError(t, c.Call(t.Context(), "bus.subscribe", map[string]any{"pattern": "demo.*"}, &sub))
	require.NoError(t, c.Call(t.Context(), "bus.unsubscribe", sub, nil))
	require.NoError(t, c.Call(t.Context(), "bus.publish", map[string]any{"topic": "demo.hello"}, nil))
	select {
	case n := <-c.Notifications():
		assert.Failf(t, "unexpected notification", "%s %s", n.Method, n.Params)
	case <-time.After(testutil.Timeout(300 * time.Millisecond)):
	}
}

func TestRPCBusSubscriptionReleasedWhenForwardingFails(t *testing.T) {
	srv, b := testutil.NewRPCServer(t)
	for range 1000 {
		_, err := b.Publish(t.Context(), "demo.x", "test", nil)
		require.NoError(t, err)
	}
	coreSide, clientSide := net.Pipe()
	srv.ServeConn(t.Context(), failingNotifyStream{jsonrpc2.NewPlainObjectStream(coreSide)}, rpc.Caller{})
	client := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(clientSide), jsonrpc2.HandlerWithError(
		func(context.Context, *jsonrpc2.Conn, *jsonrpc2.Request) (any, error) { return nil, nil }))
	t.Cleanup(func() { client.Close() })
	require.NoError(t, client.Call(t.Context(), "bus.subscribe", map[string]any{"pattern": "demo.*"}, nil))
	testutil.Eventually(t, func() bool { return !strings.Contains(testutil.Goroutines(), "bus.(*Subscription).backfill") }, 2*time.Second)
}

func subscribeRaw(t *testing.T, timeout time.Duration) (net.Conn, func(events int)) {
	t.Helper()
	dirs := testutil.ShortDirs(t)
	svc, b := testutil.NewServiceWithBusIn(t, dirs)
	srv := rpc.NewServer(svc, b, rpc.WithDirs(dirs), rpc.WithWriteTimeout(timeout))
	l, err := net.Listen("unix", dirs.CoreSocket())
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, l) }()
	t.Cleanup(func() {
		cancel()
		assert.NoError(t, <-done)
	})
	nc, err := net.Dial("unix", dirs.CoreSocket())
	require.NoError(t, err)
	t.Cleanup(func() { nc.Close() })
	_, err = nc.Write([]byte(`{"jsonrpc":"2.0","id":1,"method":"bus.subscribe","params":{"pattern":"demo.*"}}` + "\n"))
	require.NoError(t, err)
	testutil.Eventually(t, func() bool { return strings.Contains(testutil.Goroutines(), "rpc.forwardBus") }, 2*time.Second)
	payload, err := json.Marshal(map[string]string{"blob": strings.Repeat("x", 60<<10)})
	require.NoError(t, err)
	return nc, func(events int) {
		for range events {
			_, err := b.Publish(t.Context(), "demo.big", "test", payload)
			require.NoError(t, err)
		}
	}
}

func TestRPCClientThatStopsReadingIsDisconnected(t *testing.T) {
	nc, publish := subscribeRaw(t, 200*time.Millisecond)
	publish(32)
	testutil.Eventually(t, func() bool { return !strings.Contains(testutil.Goroutines(), "rpc.forwardBus") }, 2*time.Second)
	require.NoError(t, nc.SetReadDeadline(time.Now().Add(testutil.Timeout(2*time.Second))))
	_, err := io.Copy(io.Discard, nc)
	require.NoError(t, err)
}

func TestRPCClientThatReadsLateStaysConnected(t *testing.T) {
	timeout := 200 * time.Millisecond
	nc, publish := subscribeRaw(t, timeout)
	publish(10)
	testutil.Never(t, func() bool { return !strings.Contains(testutil.Goroutines(), "rpc.forwardBus") }, 3*timeout)
	require.NoError(t, nc.SetReadDeadline(time.Now().Add(testutil.Timeout(5*time.Second))))
	lines := bufio.NewReader(nc)
	for got := 0; got < 10; {
		line, err := lines.ReadString('\n')
		require.NoError(t, err, "disconnected after %d events", got)
		if strings.Contains(line, `"demo.big"`) {
			got++
		}
	}
}

func TestRPCReentrantCallsDoNotDeadlock(t *testing.T) {
	srv, _ := testutil.NewRPCServer(t)
	coreSide, pluginSide := net.Pipe()
	conn := srv.ServeConn(t.Context(), jsonrpc2.NewPlainObjectStream(coreSide), rpc.Caller{PluginID: "echo"})
	var pluginConn *jsonrpc2.Conn
	pluginConn = jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(pluginSide), jsonrpc2.AsyncHandler(jsonrpc2.HandlerWithError(
		func(ctx context.Context, _ *jsonrpc2.Conn, req *jsonrpc2.Request) (any, error) {
			var workspaces []workspace.Workspace
			err := pluginConn.Call(ctx, "workspace.list", nil, &workspaces)
			return len(workspaces), err
		})))
	t.Cleanup(func() { pluginConn.Close(); conn.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), testutil.Timeout(3*time.Second))
	defer cancel()
	var n int
	require.NoError(t, conn.Call(ctx, "plugin.ping", nil, &n))
	assert.Equal(t, 0, n)
}

func TestRPCBusCursorsAreScopedPerPlugin(t *testing.T) {
	srv, _ := testutil.NewRPCServer(t)
	conns := []*jsonrpc2.Conn{connectAs(t, srv, rpc.Caller{PluginID: "a"}), connectAs(t, srv, rpc.Caller{PluginID: "b"}), connectAs(t, srv, rpc.Caller{})}
	for i, c := range conns {
		require.NoError(t, c.Call(t.Context(), "bus.cursor.set", map[string]any{"consumer": "x", "seq": i + 1}, nil))
	}
	for i, c := range conns {
		var got struct {
			Seq int64 `json:"seq"`
		}
		require.NoError(t, c.Call(t.Context(), "bus.cursor.get", map[string]any{"consumer": "x"}, &got))
		assert.EqualValues(t, i+1, got.Seq)
	}
}

type failingNotifyStream struct {
	jsonrpc2.ObjectStream
}

func (s failingNotifyStream) WriteObject(v any) error {
	raw, err := json.Marshal(v)
	if err == nil && bytes.Contains(raw, []byte(`"method":"bus.event"`)) {
		return errors.New("write failed")
	}
	return s.ObjectStream.WriteObject(v)
}

func recvNotification(t *testing.T, c *rpc.Client) rpc.Notification {
	t.Helper()
	select {
	case n := <-c.Notifications():
		return n
	case <-time.After(testutil.Timeout(2 * time.Second)):
		require.FailNow(t, "no notification within 2s")
		return rpc.Notification{}
	}
}

func connectAs(t *testing.T, srv *rpc.Server, caller rpc.Caller) *jsonrpc2.Conn {
	t.Helper()
	coreSide, peerSide := net.Pipe()
	conn := srv.ServeConn(t.Context(), jsonrpc2.NewPlainObjectStream(coreSide), caller)
	client := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(peerSide), jsonrpc2.HandlerWithError(ignoreRequest))
	t.Cleanup(func() { client.Close(); conn.Close() })
	return client
}

func ignoreRequest(context.Context, *jsonrpc2.Conn, *jsonrpc2.Request) (any, error) {
	return nil, nil
}

func TestRPCBusHeadNamesOldestKept(t *testing.T) {
	c := startServer(t)
	var first, last bus.Event
	require.NoError(t, c.Call(t.Context(), "bus.publish", map[string]any{"topic": "demo.a"}, &first))
	require.NoError(t, c.Call(t.Context(), "bus.publish", map[string]any{"topic": "demo.b"}, &last))
	var head map[string]int64
	require.NoError(t, c.Call(t.Context(), "bus.head", nil, &head))
	assert.Equal(t, map[string]int64{"seq": last.Seq, "oldest": first.Seq}, head)
}
