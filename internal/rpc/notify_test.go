package rpc_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/rpc"
	"clubmate/internal/session"
	"clubmate/internal/testutil"
	"clubmate/internal/workspace"
)

func TestNotifyPostValidatesAndPublishes(t *testing.T) {
	c, b := startServerWithBus(t)
	p, other := createWorkspace(t, c), createWorkspace(t, c)
	var s session.Session
	require.NoError(t, c.Call(t.Context(), "session.create", map[string]any{"workspaceId": other.ID, "command": []string{"sh", "-c", "exec cat"}}, &s))
	t.Cleanup(func() { c.Call(context.Background(), "session.kill", map[string]string{"id": s.ID}, nil) })

	for name, params := range map[string]map[string]any{
		"unknown kind":      {"workspaceId": p.ID, "message": "hi", "kind": "urgent"},
		"empty message":     {"workspaceId": p.ID, "message": "  "},
		"foreign session":   {"workspaceId": p.ID, "message": "hi", "session": s.ID},
		"malformed session": {"workspaceId": p.ID, "message": "hi", "session": "../x"},
		"foreign collapse":  {"workspaceId": p.ID, "message": "hi", "collapse": "agt_0123456789abcdef"},
		"long request":      {"workspaceId": p.ID, "message": "hi", "request": strings.Repeat("r", 129)},
		"open without page": {"workspaceId": p.ID, "message": "hi", "open": map[string]any{"section": "factory"}},
	} {
		assert.ErrorIs(t, c.Call(t.Context(), "notify.post", params, nil), rpc.ErrInvalidParams, name)
	}

	var res struct {
		ID string `json:"id"`
	}
	require.NoError(t, c.Call(t.Context(), "notify.post", map[string]any{"workspaceId": other.ID, "session": s.ID, "collapse": s.ID, "quiet": true, "always": true, "source": "Product", "macMessage": "Waits", "title": "Claude", "request": "lg_1", "open": map[string]any{"section": "factory", "page": "morning"}, "message": strings.Repeat("x", 1500)}, &res))
	events := testutil.WaitEvents(t, b, "notify.posted", func(e []bus.Event) bool { return len(e) > 0 })
	require.Len(t, events, 1)
	var got map[string]any
	require.NoError(t, json.Unmarshal(events[0].Payload, &got))
	assert.Equal(t, res.ID, got["id"])
	assert.Equal(t, other.ID, got["workspace"])
	assert.Equal(t, s.ID, got["session"])
	assert.Equal(t, s.ID, got["collapse"])
	assert.Equal(t, true, got["quiet"])
	assert.NotContains(t, got, "always", "only a plugin decides a notification ignores the session's policy")
	assert.NotContains(t, got, "source", "only a plugin names where a notification comes from")
	assert.NotContains(t, got, "macMessage", "only a plugin words a notification for the Mac apart from the phone")
	assert.NotContains(t, got, "open", "only a plugin names the page a click opens")
	assert.Equal(t, "Claude", got["title"])
	assert.Equal(t, "lg_1", got["request"])
	assert.Equal(t, "info", got["kind"])
	assert.Len(t, []rune(got["message"].(string)), 1000)
	assert.NotEmpty(t, got["ts"])
}

func TestNotifyPostRateLimitsPerWorkspaceAndInAll(t *testing.T) {
	c := startServer(t)
	post := func(workspaceID string) error {
		return c.Call(t.Context(), "notify.post", map[string]any{"workspaceId": workspaceID, "message": "hi"}, nil)
	}
	first := createWorkspace(t, c)
	for range 5 {
		require.NoError(t, post(first.ID))
	}
	assert.ErrorIs(t, post(first.ID), rpc.ErrRateLimited)
	for range 3 {
		p := createWorkspace(t, c)
		for range 5 {
			require.NoError(t, post(p.ID))
		}
	}
	assert.ErrorIs(t, post(createWorkspace(t, c).ID), rpc.ErrRateLimited)
}

func TestNotifyPostPluginHasItsOwnBudget(t *testing.T) {
	srv, _ := testutil.NewRPCServer(t)
	cli := connectAs(t, srv, rpc.Caller{})
	agents := connectAs(t, srv, rpc.Caller{PluginID: "agents", PID: os.Getpid()})
	var ws workspace.Workspace
	require.NoError(t, cli.Call(t.Context(), "workspace.create", map[string]any{"name": "demo"}, &ws))
	for range 5 {
		require.NoError(t, cli.Call(t.Context(), "notify.post", map[string]any{"workspaceId": ws.ID, "message": "hi"}, nil))
	}
	require.ErrorContains(t, cli.Call(t.Context(), "notify.post", map[string]any{"workspaceId": ws.ID, "message": "hi"}, nil), "too many notifications")
	assert.NoError(t, agents.Call(t.Context(), "notify.post", map[string]any{"workspaceId": ws.ID, "message": "may I?", "kind": "permission"}, nil))
}
