package testutil

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/core"
	"clubmate/internal/kv"
	"clubmate/internal/paths"
	"clubmate/internal/plugin"
	"clubmate/internal/rpc"
	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/session"
	"clubmate/internal/workspace"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

const (
	harnessStopTimeout = 15 * time.Second
	harnessWait        = 5 * time.Second
	pluginShutdownWait = 2 * time.Second
	pluginLogTail      = 16 << 10
)

type PluginHarness struct {
	Svc     *core.Service
	Bus     *bus.Bus
	Srv     *rpc.Server
	Sup     *plugin.Supervisor
	Store   *internalsdui.Store
	Routes  *internalsdui.Routes
	Screens *internalsdui.ScreenStore
	KV      *kv.Store
	KVPath  string
	Control *plugin.Control
	Dirs    paths.Dirs
	client  *rpc.Client
	logs    SyncBuffer
}

type noopHandler struct{}

func NewPluginHarness(t *testing.T, pluginDirs ...string) *PluginHarness {
	t.Helper()
	t.Setenv("SHELL", "/bin/sh")
	h := NewHarness(t)
	h.Start(t, pluginDirs...)
	return h
}

func NewHarness(t *testing.T, opts ...plugin.SupervisorOption) *PluginHarness {
	t.Helper()
	h := &PluginHarness{Store: internalsdui.NewStore(), Routes: internalsdui.NewRoutes(nil), Screens: internalsdui.NewScreenStore(), Dirs: ShortDirs(t)}
	h.Svc, h.Bus = NewServiceWithBusIn(t, h.Dirs, core.WithExcludePIDs(func() []int { return h.Sup.PIDs() }))
	h.KVPath = filepath.Join(t.TempDir(), "plugins.db")
	store, err := kv.Open(h.KVPath)
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })
	h.KV = store
	h.Srv = rpc.NewServer(h.Svc, h.Bus, rpc.WithKV(store))
	opts = append([]plugin.SupervisorOption{plugin.WithShutdownTimeout(Timeout(pluginShutdownWait)), plugin.WithOnStop(h.clearOwner), plugin.WithOnRunning(h.Screens.MarkRunning), plugin.WithBus(h.Bus), plugin.WithEnabled(func(m plugin.Manifest) bool { return h.Control.StartEnabled(m) })}, opts...)
	h.Sup = plugin.NewSupervisor(h.Srv, h.Dirs, slog.New(slog.NewTextHandler(&h.logs, nil)), opts...)
	h.Srv.SetPluginRestart(h.Sup.Restart)
	return h
}

func (h *PluginHarness) clearOwner(id string) {
	h.Store.ClearOwner(id)
	h.Screens.ClearOwner(id)
}

func (h *PluginHarness) Start(t *testing.T, searchPath ...string) {
	t.Helper()
	manifests, errs := plugin.Discover(searchPath)
	require.Empty(t, errs)
	control, err := plugin.NewControl(context.Background(), h.KV, manifests)
	require.NoError(t, err)
	h.Control = control
	router := plugin.NewRouter(h.Sup)
	require.NoError(t, control.Attach(h.Sup, router))
	h.Srv.SetPluginControl(control)
	h.Routes = internalsdui.NewRoutes(plugin.ScreenDefs(manifests))
	h.Srv.SetUI(h.Store, internalsdui.NewSections(plugin.SectionDefs(manifests), plugin.ViewDefs(manifests, slog.New(slog.DiscardHandler))...), h.Routes, h.Screens, router)
	h.Sup.Start(context.Background(), manifests)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), Timeout(harnessStopTimeout))
		defer cancel()
		h.Sup.Stop(ctx)
	})
	t.Cleanup(func() { h.reportFailure(t) })
}

func (h *PluginHarness) Client(t *testing.T) *rpc.Client {
	t.Helper()
	if h.client != nil {
		return h.client
	}
	l, err := net.Listen("unix", h.Dirs.CoreSocket())
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- h.Srv.Serve(ctx, l) }()
	c, err := rpc.Dial(t.Context(), h.Dirs.CoreSocket())
	require.NoError(t, err)
	t.Cleanup(func() {
		c.Close()
		cancel()
		assert.NoError(t, <-done)
	})
	h.client = c
	return c
}

func (h *PluginHarness) PluginCall(t *testing.T, pluginID, method string, params any) error {
	t.Helper()
	return h.PluginCallResult(t, pluginID, method, params, nil)
}

func (h *PluginHarness) PluginCallResult(t *testing.T, pluginID, method string, params, result any) error {
	t.Helper()
	serverSide, clientSide := net.Pipe()
	server := h.Srv.ServeConn(context.Background(), jsonrpc2.NewPlainObjectStream(serverSide), rpc.Caller{PluginID: pluginID})
	defer server.Close()
	client := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(clientSide), noopHandler{})
	defer client.Close()
	err := client.Call(t.Context(), method, params, result)
	var rpcErr *jsonrpc2.Error
	if errors.As(err, &rpcErr) {
		return rpc.NewRemoteError(rpcErr)
	}
	return err
}

func (h *PluginHarness) CreateWorkspace(t *testing.T, name string) workspace.Workspace {
	t.Helper()
	p, err := h.Svc.CreateWorkspace(t.Context(), name, nil)
	require.NoError(t, err)
	return p
}

func (h *PluginHarness) WaitSlot(t *testing.T, workspaceID, slot string, cond func(sdui.Node) bool) sdui.Node {
	t.Helper()
	return h.WaitSlotWithin(t, workspaceID, slot, harnessWait, cond)
}

func (h *PluginHarness) WaitSlotWithin(t *testing.T, workspaceID, slot string, timeout time.Duration, cond func(sdui.Node) bool) sdui.Node {
	t.Helper()
	var found sdui.Node
	Eventually(t, func() bool {
		n, ok := h.SlotNode(t, workspaceID, slot, cond)
		found = n
		return ok
	}, timeout)
	return found
}

func (h *PluginHarness) SlotNode(t *testing.T, workspaceID, slot string, cond func(sdui.Node) bool) (sdui.Node, bool) {
	t.Helper()
	var views []internalsdui.SlotView
	if err := h.Client(t).Call(t.Context(), "ui.get", map[string]string{"workspaceId": workspaceID}, &views); err != nil {
		return sdui.Node{}, false
	}
	for _, v := range views {
		if v.Slot != slot {
			continue
		}
		if n, err := v.Node(); err == nil && cond(n) {
			return n, true
		}
	}
	return sdui.Node{}, false
}

func (h *PluginHarness) WaitActivities(t *testing.T, workspaceID, plugin string, timeout time.Duration, cond func([]contract.Activity) bool) []contract.Activity {
	t.Helper()
	var got []contract.Activity
	reached := Poll(func() bool {
		var lists []contract.Activities
		if h.Client(t).Call(t.Context(), "activities.list", map[string]any{"workspace": workspaceID}, &lists) != nil {
			return false
		}
		got = nil
		for _, l := range lists {
			if l.Plugin == plugin {
				got = l.List
			}
		}
		return cond(got)
	}, timeout)
	require.True(t, reached, "activities of %s never matched: %+v", plugin, got)
	return got
}

func (h *PluginHarness) WaitRowActivity(t *testing.T, workspaceID, slot, activity string) {
	t.Helper()
	want := `"activity":` + strconv.Quote(activity)
	h.WaitSlot(t, workspaceID, slot, func(n sdui.Node) bool {
		raw, err := json.Marshal(n)
		return err == nil && strings.Contains(string(raw), want)
	})
}

func FindActivity(list []contract.Activity, id string) (contract.Activity, bool) {
	for _, a := range list {
		if a.ID == id {
			return a, true
		}
	}
	return contract.Activity{}, false
}

func (h *PluginHarness) OpenScreen(t *testing.T, workspaceID, route string, params sdui.Params) *internalsdui.ScreenSub {
	t.Helper()
	def, ok := h.Routes.Def(route)
	require.True(t, ok, "unknown screen %q", route)
	require.NoError(t, def.CheckParams(params))
	sub, _ := h.Screens.Open(internalsdui.NewScreenKey(workspaceID, route, params), internalsdui.OpenOpts{
		Owner: def.Plugin,
		Env:   sdui.Env{Idiom: "desktop", Width: "regular", Input: "pointer"},
	})
	t.Cleanup(sub.Close)
	return sub
}

func (h *PluginHarness) WaitScreen(t *testing.T, sub *internalsdui.ScreenSub, cond func(internalsdui.Frame) bool) internalsdui.Frame {
	t.Helper()
	deadline := time.After(Timeout(harnessWait))
	for {
		select {
		case <-sub.Ready():
		case <-deadline:
			require.FailNow(t, "no screen frame met the condition")
		}
		frame, ok := sub.Take()
		if !ok {
			continue
		}
		sub.Ack(frame.Rev)
		if cond(frame) {
			return frame
		}
	}
}

func (h *PluginHarness) Event(t *testing.T, workspaceID, slot, nodeID, action string, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	params := map[string]any{"workspaceId": workspaceID, "slot": slot, "nodeId": nodeID, "action": action, "value": json.RawMessage(raw)}
	require.NoError(t, h.Client(t).Call(t.Context(), "ui.event", params, nil))
}

func (h *PluginHarness) GetSession(t *testing.T, id string) session.Session {
	t.Helper()
	s, err := h.Svc.GetSession(t.Context(), id)
	require.NoError(t, err)
	return s
}

func (h *PluginHarness) WaitSessionGone(t *testing.T, id string) {
	t.Helper()
	Eventually(t, func() bool {
		_, err := h.Svc.GetSession(t.Context(), id)
		return errors.Is(err, session.ErrNotFound)
	}, harnessWait)
}

func (h *PluginHarness) reportFailure(t *testing.T) {
	if !t.Failed() {
		return
	}
	t.Logf("supervisor log:\n%s", h.logs.String())
	for _, st := range h.Sup.Statuses() {
		t.Logf("plugin %s: state %s, restarts %d, last error %q", st.ID, st.State, st.Restarts, st.LastError)
		if data, err := os.ReadFile(h.Dirs.PluginLog(st.ID)); err == nil {
			t.Logf("plugin %s log:\n%s", st.ID, tail(data, pluginLogTail))
		}
	}
}

func tail(data []byte, n int) []byte {
	if len(data) <= n {
		return data
	}
	return data[len(data)-n:]
}

type SyncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *SyncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *SyncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (noopHandler) Handle(context.Context, *jsonrpc2.Conn, *jsonrpc2.Request) {}

func (h *PluginHarness) FailKVDeletes(t *testing.T, plugin, prefix string) (heal func()) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+h.KVPath+"?_pragma=busy_timeout(5000)")
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	quote := func(v string) string { return "'" + strings.ReplaceAll(v, "'", "''") + "'" }
	name := fmt.Sprintf("fail_deletes_%d", time.Now().UnixNano())
	_, err = db.Exec(fmt.Sprintf(`CREATE TRIGGER %s BEFORE DELETE ON kv WHEN old.plugin = %s AND substr(old.key, 1, %d) = %s BEGIN SELECT RAISE(ABORT, 'delete fault'); END`, name, quote(plugin), len(prefix), quote(prefix)))
	require.NoError(t, err)
	return func() {
		_, err := db.Exec("DROP TRIGGER " + name)
		require.NoError(t, err)
	}
}

func (h *PluginHarness) FailKVReads(t *testing.T, plugin, prefix string) (heal func()) {
	t.Helper()
	heal = h.KV.FailReads(plugin, prefix)
	t.Cleanup(heal)
	return heal
}

func (h *PluginHarness) OnKVRead(t *testing.T, plugin, prefix string, fn func() error) {
	t.Helper()
	t.Cleanup(h.KV.OnRead(plugin, prefix, fn))
}
