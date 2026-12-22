package rpc_test

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
)

func TestConnectionFromUnderAnAgentProcessGetsAgentRules(t *testing.T) {
	h, ws := startAlpha(t, `{"id":"alpha.say","title":"Say","agent":true,"args":{"properties":{"path":{"type":"string"}}}},{"id":"alpha.mine","title":"Mine"},{"id":"alpha.hook","title":"Hook","hook":true}`)
	user := h.Client(t)
	require.NoError(t, user.Call(t.Context(), "core.ping", map[string]any{}, nil))
	agents := connectAs(t, h.Srv, rpc.Caller{PluginID: "agents", PID: os.Getppid()})
	require.NoError(t, agents.Call(t.Context(), "process.register", map[string]any{"workspaceId": ws.ID, "pid": os.Getpid(), "label": "Claude · repo", "agent": true}, nil))
	require.NoError(t, agents.Call(t.Context(), "process.sessions", map[string]any{"pid": os.Getpid(), "sessions": []string{"agt_x"}}, nil))
	session, err := rpc.Dial(t.Context(), h.Dirs.CoreSocket())
	require.NoError(t, err)
	t.Cleanup(func() { session.Close() })

	loose := map[string]any{"path": "a", "PATH": "b"}
	assert.NoError(t, user.Call(t.Context(), "command.run", map[string]any{"id": "alpha.say", "workspaceId": ws.ID, "args": loose}, nil))
	assert.ErrorIs(t, session.Call(t.Context(), "command.run", map[string]any{"id": "alpha.say", "workspaceId": ws.ID}, nil), rpc.ErrDenied)
	assert.ErrorIs(t, session.Call(t.Context(), "command.run", map[string]any{"id": "alpha.say", "workspaceId": ws.ID, "caller": "agt_x", "args": loose}, nil), rpc.ErrInvalidParams)
	assert.NoError(t, session.Call(t.Context(), "command.run", map[string]any{"id": "alpha.say", "workspaceId": ws.ID, "caller": "agt_x"}, nil))
	assert.ErrorContains(t, session.Call(t.Context(), "command.run", map[string]any{"id": "alpha.say", "workspaceId": ws.ID, "caller": "agt_y"}, nil), "does not come from under the agent process of session agt_y")
	assert.ErrorIs(t, session.Call(t.Context(), "command.run", map[string]any{"id": "alpha.mine", "workspaceId": ws.ID, "caller": "agt_x"}, nil), rpc.ErrDenied)
	assert.ErrorContains(t, session.Call(t.Context(), "command.run", map[string]any{"id": "alpha.hook", "workspaceId": ws.ID, "caller": "agt_x"}, nil), "plugin alpha")
	assert.ErrorIs(t, session.Call(t.Context(), "workspace.folder.add", map[string]any{"id": ws.ID, "path": t.TempDir()}, nil), rpc.ErrDenied)
	assert.NoError(t, session.Call(t.Context(), "core.ping", map[string]any{}, nil))

	say := map[string]any{"slot": "alpha.settings", "nodeId": "n", "action": "say", "value": "hi", "via": "core"}
	assert.ErrorIs(t, session.Call(t.Context(), "ui.event", say, nil), rpc.ErrDenied)
	var got map[string]any
	require.NoError(t, user.Call(t.Context(), "ui.event", say, &got))
	assert.NotContains(t, got, "via")
	require.NoError(t, agents.Call(t.Context(), "ui.event", say, &got))
	assert.Equal(t, "agents", got["via"])
}
