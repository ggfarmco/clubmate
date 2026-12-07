package rpc_test

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/kv"
	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/internal/workspace"
)

type uiStateResult struct {
	State map[string]any `json:"state"`
}

func rpcCode(t *testing.T, err error) int64 {
	t.Helper()
	var rpcErr *jsonrpc2.Error
	require.ErrorAs(t, err, &rpcErr)
	return rpcErr.Code
}

func TestUIStateRoundTripAndDelete(t *testing.T) {
	svc, b := testutil.NewServiceWithBus(t)
	srv := rpc.NewServer(svc, b)
	client, plug := connectAs(t, srv, rpc.Caller{}), connectAs(t, srv, rpc.Caller{PluginID: "a"})
	var p workspace.Workspace
	require.NoError(t, client.Call(t.Context(), "workspace.create", map[string]any{"name": "demo", "repos": []string{t.TempDir()}}, &p))

	var got uiStateResult
	require.NoError(t, client.Call(t.Context(), "ui.state.get", map[string]any{"workspaceId": p.ID}, &got))
	assert.Nil(t, got.State)

	require.NoError(t, client.Call(t.Context(), "ui.state.set", map[string]any{"workspaceId": p.ID, "state": map[string]any{"section": "terminals"}}, nil))
	require.NoError(t, client.Call(t.Context(), "ui.state.set", map[string]any{"workspaceId": p.ID, "state": map[string]any{"section": "terminals", "sidebarWidth": 200}}, nil))
	require.NoError(t, client.Call(t.Context(), "ui.state.get", map[string]any{"workspaceId": p.ID}, &got))
	assert.Equal(t, map[string]any{"section": "terminals", "sidebarWidth": float64(200)}, got.State)
	var section struct {
		Section string `json:"section"`
	}
	require.NoError(t, plug.Call(t.Context(), "ui.state.section", map[string]any{"workspaceId": p.ID}, &section))
	assert.Equal(t, "terminals", section.Section)
	events := testutil.WaitEvents(t, b, "ui.section", func(e []bus.Event) bool { return len(e) > 0 })
	require.Len(t, events, 1)
	assert.JSONEq(t, `{"workspace":"`+p.ID+`","section":"terminals","openedFor":"edit"}`, string(events[0].Payload))

	err := plug.Call(t.Context(), "ui.state.set", map[string]any{"workspaceId": p.ID, "state": map[string]any{}}, nil)
	assert.EqualValues(t, -32602, rpcCode(t, err))

	for name, state := range map[string]any{
		"array":   []int{1},
		"scalar":  "x",
		"null":    nil,
		"too big": map[string]string{"k": strings.Repeat("x", 64<<10)},
	} {
		err = client.Call(t.Context(), "ui.state.set", map[string]any{"workspaceId": p.ID, "state": state}, nil)
		assert.EqualValues(t, -32602, rpcCode(t, err), name)
	}

	err = client.Call(t.Context(), "ui.state.set", map[string]any{"workspaceId": "prj_" + strings.Repeat("0", 16), "state": map[string]any{}}, nil)
	assert.EqualValues(t, -32004, rpcCode(t, err))

	require.NoError(t, client.Call(t.Context(), "workspace.delete", map[string]any{"id": p.ID}, nil))
	err = client.Call(t.Context(), "ui.state.get", map[string]any{"workspaceId": p.ID}, nil)
	assert.EqualValues(t, -32004, rpcCode(t, err))
}

func TestUndeliveredFocusKeepsALaterFocusReason(t *testing.T) {
	svc, b := testutil.NewServiceWithBus(t)
	srv := rpc.NewServer(svc, b)
	client := connectAs(t, srv, rpc.Caller{})
	var p workspace.Workspace
	require.NoError(t, client.Call(t.Context(), "workspace.create", map[string]any{"name": "demo", "repos": []string{t.TempDir()}}, &p))

	first, err := rpc.ExpectSection(t.Context(), srv, p.ID, "editor-nvim", "review")
	require.NoError(t, err)
	_, err = rpc.ExpectSection(t.Context(), srv, p.ID, "editor-nvim", "review")
	require.NoError(t, err)
	rpc.ForgetSection(srv, p.ID, first)
	require.NoError(t, client.Call(t.Context(), "ui.state.set", map[string]any{"workspaceId": p.ID, "state": map[string]any{"section": "editor-nvim"}}, nil))

	events := testutil.WaitEvents(t, b, "ui.section", func(e []bus.Event) bool { return len(e) > 0 })
	require.Len(t, events, 1)
	assert.JSONEq(t, `{"workspace":"`+p.ID+`","section":"editor-nvim","openedFor":"review"}`, string(events[0].Payload))
}

func TestUIStatePatchMergesConcurrentKeys(t *testing.T) {
	svc, b := testutil.NewServiceWithBus(t)
	srv := rpc.NewServer(svc, b)
	client := connectAs(t, srv, rpc.Caller{})
	var p workspace.Workspace
	require.NoError(t, client.Call(t.Context(), "workspace.create", map[string]any{"name": "demo", "repos": []string{t.TempDir()}}, &p))
	patch := func(key string, value any) error {
		return client.Call(t.Context(), "ui.state.patch", map[string]any{"workspaceId": p.ID, "key": key, "value": value}, nil)
	}

	want := map[string]any{"section": "terminals"}
	var wg sync.WaitGroup
	for i := range 20 {
		key := "k" + strconv.Itoa(i)
		want[key] = float64(i)
		wg.Go(func() { assert.NoError(t, patch(key, i)) })
	}
	wg.Go(func() { assert.NoError(t, patch("section", "terminals")) })
	wg.Wait()
	var got uiStateResult
	require.NoError(t, client.Call(t.Context(), "ui.state.get", map[string]any{"workspaceId": p.ID}, &got))
	assert.Equal(t, want, got.State)
	events := testutil.WaitEvents(t, b, "ui.section", func(e []bus.Event) bool { return len(e) > 0 })
	require.Len(t, events, 1)
	assert.JSONEq(t, `{"workspace":"`+p.ID+`","section":"terminals","openedFor":"edit"}`, string(events[0].Payload))

	require.NoError(t, patch("k0", nil))
	var deleted uiStateResult
	require.NoError(t, client.Call(t.Context(), "ui.state.get", map[string]any{"workspaceId": p.ID}, &deleted))
	assert.NotContains(t, deleted.State, "k0")

	assert.EqualValues(t, -32602, rpcCode(t, patch("", 1)))
	assert.EqualValues(t, -32602, rpcCode(t, patch("big", strings.Repeat("x", 64<<10))))
}

func TestMigrateUIStateMovesClientKV(t *testing.T) {
	svc, b := testutil.NewServiceWithBus(t)
	store, err := kv.Open(filepath.Join(t.TempDir(), "plugins.db"))
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })
	srv := rpc.NewServer(svc, b, rpc.WithKV(store))
	client := connectAs(t, srv, rpc.Caller{})
	var moved, kept workspace.Workspace
	require.NoError(t, client.Call(t.Context(), "workspace.create", map[string]any{"name": "moved"}, &moved))
	require.NoError(t, client.Call(t.Context(), "workspace.create", map[string]any{"name": "kept"}, &kept))
	require.NoError(t, client.Call(t.Context(), "ui.state.set", map[string]any{"workspaceId": kept.ID, "state": map[string]any{"section": "agents"}}, nil))
	orphan := "prj_" + strings.Repeat("0", 16)
	for id, state := range map[string]string{moved.ID: `{"section":"terminals"}`, kept.ID: `{"section":"stale"}`, orphan: `{}`} {
		require.NoError(t, store.Set(t.Context(), "@client", id, json.RawMessage(state)))
	}

	require.NoError(t, srv.MigrateUIState(t.Context()))
	require.NoError(t, srv.MigrateUIState(t.Context()))

	for id, want := range map[string]string{moved.ID: "terminals", kept.ID: "agents"} {
		var got uiStateResult
		require.NoError(t, client.Call(t.Context(), "ui.state.get", map[string]any{"workspaceId": id}, &got))
		assert.Equal(t, map[string]any{"section": want}, got.State)
	}
	keys, err := store.List(t.Context(), "@client", "")
	require.NoError(t, err)
	assert.Empty(t, keys)
}

func TestUIScreenSetPublishes(t *testing.T) {
	svc, b := testutil.NewServiceWithBus(t)
	srv := rpc.NewServer(svc, b)
	client := connectAs(t, srv, rpc.Caller{})
	var p workspace.Workspace
	require.NoError(t, client.Call(t.Context(), "workspace.create", map[string]any{"name": "demo", "repos": []string{t.TempDir()}}, &p))
	require.NoError(t, client.Call(t.Context(), "ui.state.patch", map[string]any{"workspaceId": p.ID, "key": "section", "value": "backlog"}, nil))
	screen := map[string]any{"workspaceId": p.ID, "onScreen": []string{"session:a", "session:b"}, "behind": []string{"nvim:/r"}, "keys": "session:b", "split": "session:b"}

	require.NoError(t, client.Call(t.Context(), "ui.screen.set", screen, nil))
	require.NoError(t, client.Call(t.Context(), "ui.screen.set", screen, nil))

	want := `{"workspace":"` + p.ID + `","section":"backlog","onScreen":["session:a","session:b"],"behind":["nvim:/r"],"keys":"session:b","split":"session:b"}`
	events := testutil.WaitEvents(t, b, "ui.screen", func(e []bus.Event) bool { return len(e) > 0 })
	require.Len(t, events, 1)
	assert.JSONEq(t, want, string(events[0].Payload))
	var got json.RawMessage
	require.NoError(t, client.Call(t.Context(), "ui.state.screen", map[string]any{"workspaceId": p.ID}, &got))
	assert.JSONEq(t, want, string(got))
	var state uiStateResult
	require.NoError(t, client.Call(t.Context(), "ui.state.get", map[string]any{"workspaceId": p.ID}, &state))
	assert.Equal(t, map[string]any{"section": "backlog"}, state.State)
}

func TestUIScreenFollowsTheSavedSection(t *testing.T) {
	svc, b := testutil.NewServiceWithBus(t)
	client := connectAs(t, rpc.NewServer(svc, b), rpc.Caller{})
	var p workspace.Workspace
	require.NoError(t, client.Call(t.Context(), "workspace.create", map[string]any{"name": "demo", "repos": []string{t.TempDir()}}, &p))
	require.NoError(t, client.Call(t.Context(), "ui.screen.set", map[string]any{"workspaceId": p.ID, "onScreen": []string{"session:a"}}, nil))

	require.NoError(t, client.Call(t.Context(), "ui.state.patch", map[string]any{"workspaceId": p.ID, "key": "section", "value": "wiki"}, nil))

	events := testutil.WaitEvents(t, b, "ui.screen", func(e []bus.Event) bool { return len(e) == 2 })
	assert.JSONEq(t, `{"workspace":"`+p.ID+`","section":"wiki","onScreen":["session:a"]}`, string(events[1].Payload))
}

func TestUIScreenClearedOnDisconnect(t *testing.T) {
	svc, b := testutil.NewServiceWithBus(t)
	srv := rpc.NewServer(svc, b)
	client, other := connectAs(t, srv, rpc.Caller{}), connectAs(t, srv, rpc.Caller{})
	var p workspace.Workspace
	require.NoError(t, client.Call(t.Context(), "workspace.create", map[string]any{"name": "demo", "repos": []string{t.TempDir()}}, &p))
	require.NoError(t, client.Call(t.Context(), "ui.screen.set", map[string]any{"workspaceId": p.ID, "onScreen": []string{"session:a"}}, nil))

	require.NoError(t, client.Close())

	events := testutil.WaitEvents(t, b, "ui.screen", func(e []bus.Event) bool { return len(e) == 2 })
	assert.JSONEq(t, `{"workspace":"`+p.ID+`","section":"","onScreen":[]}`, string(events[1].Payload))
	var got struct {
		OnScreen []string `json:"onScreen"`
	}
	require.NoError(t, other.Call(t.Context(), "ui.state.screen", map[string]any{"workspaceId": p.ID}, &got))
	assert.Empty(t, got.OnScreen)
}

func TestUIScreenRefusedFromPlugin(t *testing.T) {
	svc, b := testutil.NewServiceWithBus(t)
	srv := rpc.NewServer(svc, b)
	client, plug := connectAs(t, srv, rpc.Caller{}), connectAs(t, srv, rpc.Caller{PluginID: "a"})
	var p workspace.Workspace
	require.NoError(t, client.Call(t.Context(), "workspace.create", map[string]any{"name": "demo", "repos": []string{t.TempDir()}}, &p))

	err := plug.Call(t.Context(), "ui.screen.set", map[string]any{"workspaceId": p.ID, "onScreen": []string{"session:a"}}, nil)

	assert.EqualValues(t, -32602, rpcCode(t, err))
}

func TestUIScreenViewsRoundTrip(t *testing.T) {
	svc, b := testutil.NewServiceWithBus(t)
	srv := rpc.NewServer(svc, b)
	client := connectAs(t, srv, rpc.Caller{})
	var p workspace.Workspace
	require.NoError(t, client.Call(t.Context(), "workspace.create", map[string]any{"name": "demo", "repos": []string{t.TempDir()}}, &p))

	require.NoError(t, client.Call(t.Context(), "ui.screen.set", map[string]any{
		"workspaceId": p.ID, "onScreen": []string{"session:a"},
		"views": []string{"agents:session/a", "wiki:page/x"}, "viewsBehind": []string{"terminals:t1"}, "viewsKeys": "agents:session/a",
	}, nil))

	want := `{"workspace":"` + p.ID + `","section":"","onScreen":["session:a"],"views":["agents:session/a","wiki:page/x"],"viewsBehind":["terminals:t1"],"viewsKeys":"agents:session/a"}`
	events := testutil.WaitEvents(t, b, "ui.screen", func(e []bus.Event) bool { return len(e) > 0 })
	assert.JSONEq(t, want, string(events[0].Payload))
	var got json.RawMessage
	require.NoError(t, client.Call(t.Context(), "ui.state.screen", map[string]any{"workspaceId": p.ID}, &got))
	assert.JSONEq(t, want, string(got))
}

func TestUIScreenViewsOnlyChangePublishes(t *testing.T) {
	svc, b := testutil.NewServiceWithBus(t)
	client := connectAs(t, rpc.NewServer(svc, b), rpc.Caller{})
	var p workspace.Workspace
	require.NoError(t, client.Call(t.Context(), "workspace.create", map[string]any{"name": "demo", "repos": []string{t.TempDir()}}, &p))
	set := func(views ...string) {
		require.NoError(t, client.Call(t.Context(), "ui.screen.set", map[string]any{"workspaceId": p.ID, "onScreen": []string{"page:wiki"}, "views": views}, nil))
	}

	set("wiki:page/a")
	set("wiki:page/b")

	events := testutil.WaitEvents(t, b, "ui.screen", func(e []bus.Event) bool { return len(e) == 2 })
	assert.Contains(t, string(events[1].Payload), `"views":["wiki:page/b"]`)
}
