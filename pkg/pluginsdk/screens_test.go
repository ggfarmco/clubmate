package pluginsdk_test

import (
	"context"
	"encoding/json"
	"net"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/plugin"
	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const screenRoute = "t.item"

type sentScreen struct {
	WorkspaceID string      `json:"workspaceId"`
	Route       string      `json:"route"`
	Params      sdui.Params `json:"params"`
	Screen      sdui.Screen `json:"screen"`
}

type sentRev struct {
	Epoch string `json:"epoch"`
	Rev   int64  `json:"rev"`
}

type screenCore struct {
	renders chan sentScreen
	rev     *atomic.Int64
}

func (c screenCore) Handle(ctx context.Context, conn *jsonrpc2.Conn, req *jsonrpc2.Request) {
	if req.Method != "ui.screen.render" {
		_ = conn.ReplyWithError(ctx, req.ID, &jsonrpc2.Error{Code: jsonrpc2.CodeMethodNotFound, Message: req.Method})
		return
	}
	var r sentScreen
	_ = json.Unmarshal(*req.Params, &r)
	c.renders <- r
	_ = conn.Reply(ctx, req.ID, map[string]any{"epoch": "ep", "rev": c.rev.Add(1)})
}

type screenPlugin struct {
	conn    *jsonrpc2.Conn
	host    *pluginsdk.Host
	renders chan sentScreen
	version atomic.Int64
	calls   atomic.Int64
	marked  chan struct{}
	holding chan struct{}
	release chan struct{}
}

func startScreenPlugin(t *testing.T) *screenPlugin {
	t.Helper()
	sp := &screenPlugin{renders: make(chan sentScreen, 64), marked: make(chan struct{}, 1), holding: make(chan struct{}, 1), release: make(chan struct{})}
	coreSide, pluginSide := net.Pipe()
	sp.conn = jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(coreSide), screenCore{renders: sp.renders, rev: &atomic.Int64{}})
	t.Cleanup(func() { sp.conn.Close() })
	ready := make(chan *pluginsdk.Host, 1)
	go func() {
		_ = pluginsdk.RunConn(t.Context(), pluginSide, pluginsdk.Plugin{
			Init: func(_ context.Context, h *pluginsdk.Host) error {
				h.Screen(screenRoute, func(_ context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
					sp.calls.Add(1)
					version := sp.version.Load()
					if version < 0 {
						sp.holding <- struct{}{}
						<-sp.release
					}
					return sdui.Screen{Tree: sdui.Text(r.Params["id"] + ":" + strconv.FormatInt(version, 10))}, nil
				})
				ready <- h
				return nil
			},
			BusEvent: func(context.Context, *pluginsdk.Host, string, pluginsdk.Event) {
				sp.marked <- struct{}{}
			},
		})
	}()
	require.NoError(t, sp.conn.Call(t.Context(), "plugin.initialize", map[string]any{"protocol": 1, "pluginId": "t"}, nil))
	select {
	case sp.host = <-ready:
	case <-time.After(testutil.Timeout(3 * time.Second)):
		t.Fatal("Init not called")
	}
	return sp
}

func (sp *screenPlugin) lifecycle(t *testing.T, method, id string, gen int64) {
	t.Helper()
	require.NoError(t, sp.conn.Notify(t.Context(), method, map[string]any{"workspaceId": "ws", "route": screenRoute, "params": sdui.Params{"id": id}, "gen": gen}))
}

func (sp *screenPlugin) nextRender(t *testing.T) sentScreen {
	t.Helper()
	select {
	case r := <-sp.renders:
		return r
	case <-time.After(testutil.Timeout(3 * time.Second)):
		t.Fatal("no screen render")
		return sentScreen{}
	}
}

func (sp *screenPlugin) waitText(t *testing.T, text string) {
	t.Helper()
	deadline := time.After(testutil.Timeout(3 * time.Second))
	for {
		select {
		case r := <-sp.renders:
			if r.Screen.Tree.Props["text"] == text {
				return
			}
		case <-deadline:
			t.Fatalf("no render of %q", text)
		}
	}
}

func (sp *screenPlugin) refresh(t *testing.T) <-chan map[string]sentRev {
	t.Helper()
	sp.host.On(screenRoute, "refresh", func(ctx context.Context, e pluginsdk.UIEvent) (sdui.Result, error) {
		return sdui.Result{}, sp.host.Invalidate(ctx, e.WorkspaceID, screenRoute, e.Params)
	})
	revs := make(chan map[string]sentRev, 1)
	go func() {
		var reply struct {
			Revs map[string]sentRev `json:"revs"`
		}
		assert.NoError(t, sp.conn.Call(t.Context(), "ui.event", map[string]any{"workspaceId": "ws", "route": screenRoute, "params": sdui.Params{"id": "a"}, "action": "refresh"}, &reply))
		revs <- reply.Revs
	}()
	return revs
}

func nextRevs(t *testing.T, revs <-chan map[string]sentRev) map[string]sentRev {
	t.Helper()
	select {
	case r := <-revs:
		return r
	case <-time.After(testutil.Timeout(3 * time.Second)):
		t.Fatal("no ui.event reply")
		return nil
	}
}

func TestActionWaitsForTheRunningRenderAndNamesItsRev(t *testing.T) {
	sp := startScreenPlugin(t)
	sp.lifecycle(t, "ui.screen.opened", "a", 1)
	sp.waitText(t, "a:0")
	sp.version.Store(-1)
	running := make(chan error, 1)
	go func() { running <- sp.host.Invalidate(t.Context(), "ws", screenRoute, nil) }()
	select {
	case <-sp.holding:
	case <-time.After(testutil.Timeout(3 * time.Second)):
		t.Fatal("no held render")
	}
	sp.version.Store(2)
	revs := sp.refresh(t)
	testutil.Never(t, func() bool { return len(revs) > 0 }, 300*time.Millisecond)
	close(sp.release)
	assert.Equal(t, map[string]sentRev{"t.item?id=a": {Epoch: "ep", Rev: 3}}, nextRevs(t, revs))
	require.NoError(t, <-running)
}

func TestActionNamesTheRevOfAnUnchangedScreen(t *testing.T) {
	sp := startScreenPlugin(t)
	sp.lifecycle(t, "ui.screen.opened", "a", 1)
	sp.waitText(t, "a:0")
	assert.Equal(t, map[string]sentRev{"t.item?id=a": {Epoch: "ep", Rev: 1}}, nextRevs(t, sp.refresh(t)))
	assert.Empty(t, sp.renders)
}

func TestInvalidateRendersOnlyOpenInstances(t *testing.T) {
	sp := startScreenPlugin(t)
	sp.lifecycle(t, "ui.screen.opened", "a", 1)
	sp.waitText(t, "a:0")
	sp.version.Store(1)
	require.NoError(t, sp.host.Invalidate(t.Context(), "ws", screenRoute, sdui.Params{"id": "b"}))
	require.NoError(t, sp.host.Invalidate(t.Context(), "ws", screenRoute, nil))
	got := sp.nextRender(t)
	assert.Equal(t, sdui.Params{"id": "a"}, got.Params)
	assert.Equal(t, "a:1", got.Screen.Tree.Props["text"])
}

func TestEqualScreenIsNotSentAgain(t *testing.T) {
	sp := startScreenPlugin(t)
	sp.lifecycle(t, "ui.screen.opened", "a", 1)
	sp.waitText(t, "a:0")
	require.NoError(t, sp.host.Invalidate(t.Context(), "ws", screenRoute, nil))
	testutil.Eventually(t, func() bool { return sp.calls.Load() == 2 }, 3*time.Second)
	testutil.Never(t, func() bool { return len(sp.renders) > 0 }, 300*time.Millisecond)
}

func TestRepeatedOpenedOfOneGenIsNotRenderedAgain(t *testing.T) {
	sp := startScreenPlugin(t)
	sp.lifecycle(t, "ui.screen.opened", "a", 1)
	sp.waitText(t, "a:0")
	sp.lifecycle(t, "ui.screen.opened", "a", 1)
	testutil.Never(t, func() bool { return sp.calls.Load() > 1 }, 300*time.Millisecond)
}

func TestFastOpenCloseOpenKeepsTheInstance(t *testing.T) {
	sp := startScreenPlugin(t)
	sp.lifecycle(t, "ui.screen.opened", "a", 1)
	sp.lifecycle(t, "ui.screen.closed", "a", 1)
	sp.lifecycle(t, "ui.screen.opened", "a", 2)
	sp.lifecycle(t, "ui.screen.closed", "a", 1)
	require.NoError(t, sp.conn.Notify(t.Context(), "bus.event", map[string]any{"subscription": "s", "event": map[string]any{"topic": "mark"}}))
	select {
	case <-sp.marked:
	case <-time.After(testutil.Timeout(3 * time.Second)):
		t.Fatal("notifications not handled")
	}
	sp.version.Store(1)
	require.NoError(t, sp.host.Invalidate(t.Context(), "ws", screenRoute, nil))
	sp.waitText(t, "a:1")
}

func TestOpenInstanceIsRenderedAgainAfterAPluginRestart(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	h := testutil.NewHarness(t, plugin.WithEnv("ECHO_SCREEN=alpha.list"))
	h.Start(t, testutil.EchoPluginDirAs(t, `{"id":"alpha","name":"Alpha","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"sections":[{"id":"alpha","title":"Alpha"}],"screens":[{"id":"alpha.list"}]}}`))
	ws := h.CreateWorkspace(t, "demo").ID
	sub := h.OpenScreen(t, ws, "alpha.list", nil)
	first := h.WaitScreen(t, sub, func(f internalsdui.Frame) bool { return f.Tree != nil })
	firstPID := pluginPID(t, h)
	require.NoError(t, h.Sup.Restart("alpha"))
	var gone bool
	again := h.WaitScreen(t, sub, func(f internalsdui.Frame) bool {
		gone = gone || f.Gone
		return f.Rev > first.Rev
	})
	assert.False(t, gone)
	assert.True(t, again.Stale == nil || !*again.Stale)
	raw, err := json.Marshal(again.Ops)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), strconv.Itoa(firstPID))
	assert.Contains(t, string(raw), strconv.Itoa(pluginPID(t, h)))
}

func pluginPID(t *testing.T, h *testutil.PluginHarness) int {
	t.Helper()
	for _, st := range h.Sup.Statuses() {
		if st.ID == "alpha" {
			return st.PID
		}
	}
	t.Fatal("no plugin alpha")
	return 0
}

func TestOnCloseRunsForTheClosingOfTheOpenInstance(t *testing.T) {
	sp := startScreenPlugin(t)
	closed := make(chan pluginsdk.ScreenRequest, 2)
	sp.host.OnClose(screenRoute, func(_ context.Context, r pluginsdk.ScreenRequest) { closed <- r })
	sp.lifecycle(t, "ui.screen.opened", "a", 2)
	sp.waitText(t, "a:0")

	sp.lifecycle(t, "ui.screen.closed", "a", 1)
	testutil.Never(t, func() bool { return len(closed) > 0 }, 300*time.Millisecond)
	sp.lifecycle(t, "ui.screen.closed", "a", 2)

	select {
	case r := <-closed:
		assert.Equal(t, pluginsdk.ScreenRequest{WorkspaceID: "ws", Route: screenRoute, Params: sdui.Params{"id": "a"}}, r)
	case <-time.After(testutil.Timeout(3 * time.Second)):
		t.Fatal("OnClose not called")
	}
}
