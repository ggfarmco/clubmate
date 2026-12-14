package rpc_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/plugin"
	"clubmate/internal/rpc"
	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
)

func serveAt(t *testing.T, srv *rpc.Server, socket string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(socket), 0o700))
	l, err := net.Listen("unix", socket)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, l) }()
	t.Cleanup(func() {
		cancel()
		assert.NoError(t, <-done)
	})
}

func startTestAppRoot(t *testing.T) (*rpc.Client, string) {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "tap")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(root) })
	svc, b := testutil.NewServiceWithBus(t)
	socket := filepath.Join(root, "real.sock")
	serveAt(t, rpc.NewServer(svc, b, rpc.WithTestAppRoot(root)), socket)
	c, err := rpc.Dial(t.Context(), socket)
	require.NoError(t, err)
	t.Cleanup(func() { c.Close() })
	return c, root
}

func startTestInstance(t *testing.T, root, name string, routes ...internalsdui.ScreenRoute) string {
	t.Helper()
	return startTestInstanceUI(t, root, name, internalsdui.NewStore(), internalsdui.NewSections(nil), routes...)
}

func startTestInstanceUI(t *testing.T, root, name string, store *internalsdui.Store, sections *internalsdui.Sections, routes ...internalsdui.ScreenRoute) string {
	t.Helper()
	srv, _ := testutil.NewRPCServer(t)
	sup := plugin.NewSupervisor(srv, testutil.ShortDirs(t), slog.New(slog.DiscardHandler))
	srv.SetUI(store, sections, internalsdui.NewRoutes(routes), internalsdui.NewScreenStore(), plugin.NewRouter(sup))
	socket := filepath.Join(root, "clubmate-test-"+name, "run", "core.sock")
	serveAt(t, srv, socket)
	return socket
}

func TestTestAppCommandRunIsAgentCall(t *testing.T) {
	c, root := startTestAppRoot(t)
	startTestInstance(t, root, "demo")
	err := c.Call(t.Context(), "testapp.call", map[string]any{"instance": "demo", "method": "command.run", "params": map[string]any{
		"id": "workspace.worktree.set", "args": map[string]any{"id": "prj_x", "repo": "/a", "path": ""},
	}}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown command")
}

func TestTestAppActIsAgentCall(t *testing.T) {
	c, root := startTestAppRoot(t)
	startTestInstance(t, root, "demo", internalsdui.ScreenRoute{ScreenDef: internalsdui.ScreenDef{ID: "alpha.home"}, Plugin: "alpha", Scope: internalsdui.ScopeApp})
	err := c.Call(t.Context(), "testapp.call", map[string]any{"instance": "demo", "method": "ui.act", "params": map[string]any{"route": "alpha.home", "action": "say"}}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "an agent acts only on an open screen")
}

func TestTestAppUIEventIsAgentCall(t *testing.T) {
	c, root := startTestAppRoot(t)
	store := internalsdui.NewStore()
	sections := internalsdui.NewSections([]internalsdui.Section{{SectionDef: internalsdui.SectionDef{ID: "alpha", Scope: internalsdui.ScopeApp, Slots: []string{"popup"}}, Plugin: "alpha"}})
	_, err := store.RenderJSON(t.Context(), "", "alpha.popup", "alpha", json.RawMessage(`{"type":"button","id":"kill","props":{"label":"Kill","confirm":"Kill it?"}}`))
	require.NoError(t, err)
	startTestInstanceUI(t, root, "demo", store, sections)

	err = c.Call(t.Context(), "testapp.call", map[string]any{"instance": "demo", "method": "ui.event", "params": map[string]any{"slot": "alpha.popup", "nodeId": "kill", "action": "kill"}}, nil)

	require.Error(t, err)
	assert.Contains(t, err.Error(), `action "kill" needs the user's confirmation`)
}

func TestTestAppCallRejects(t *testing.T) {
	c, root := startTestAppRoot(t)
	startTestInstance(t, root, "demo")
	for _, tc := range []struct{ instance, method, want string }{
		{"demo", "fs.read", `method "fs.read" is not allowed`},
		{"../x", "workspace.list", `invalid instance name "../x"`},
		{"gone", "workspace.list", "instance gone is not running"},
		{"demo", "ui.snapshot", "out must be inside"},
		{"demo", "ui.pointer", "file must be inside"},
	} {
		err := c.Call(t.Context(), "testapp.call", map[string]any{"instance": tc.instance, "method": tc.method, "params": map[string]any{"out": "/etc/x", "action": "drop", "node": "n", "file": "/etc/passwd"}}, nil)
		require.Error(t, err, tc.instance)
		assert.Contains(t, err.Error(), tc.want)
	}
}

func TestTestAppRefusesSharedDir(t *testing.T) {
	c, root := startTestAppRoot(t)
	startTestInstance(t, root, "demo")
	require.NoError(t, os.Chmod(filepath.Join(root, "clubmate-test-demo"), 0o777))
	err := c.Call(t.Context(), "testapp.call", map[string]any{"instance": "demo", "method": "workspace.list"}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "instance demo is not running")
}

func TestAgentUIEventRefusesConfirmedAction(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t, manifestJSON("alpha", `{"sections":[{"id":"alpha","title":"Alpha","slots":["popup"]}]}`)))
	testutil.Eventually(t, func() bool {
		st := h.Sup.Statuses()
		return len(st) == 1 && st[0].State == plugin.StateRunning
	}, 5*time.Second)
	p := h.CreateWorkspace(t, "demo")
	tree := map[string]any{"type": "stack", "props": map[string]any{"direction": "vertical"}, "children": []any{
		map[string]any{"type": "list", "id": "files", "props": map[string]any{"items": []any{
			map[string]any{"id": "a.go", "label": "a.go", "menu": []any{map[string]any{"action": "discard", "label": "Discard", "confirm": "Discard a.go?"}}},
		}}},
		map[string]any{"type": "button", "id": "kill", "props": map[string]any{"label": "Kill", "confirm": "Kill it?"}},
		map[string]any{"type": "form", "id": "edit", "props": map[string]any{"action": "save"}, "children": []any{
			map[string]any{"type": "button", "id": "go", "props": map[string]any{"label": "Save", "confirm": "Overwrite?"}},
		}},
	}}
	require.NoError(t, h.PluginCall(t, "alpha", "ui.render", map[string]any{"workspaceId": p.ID, "slot": "alpha.popup", "tree": tree}))
	for _, tc := range []struct{ node, action string }{{"files", "discard"}, {"ghost", "discard"}, {"kill", "kill"}, {"edit", "save"}} {
		err := h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": p.ID, "slot": "alpha.popup", "nodeId": tc.node, "action": tc.action, "value": "a.go", "agent": true}, nil)
		require.Error(t, err, tc.node)
		assert.Contains(t, err.Error(), fmt.Sprintf("action %q needs the user's confirmation", tc.action))
	}
}
