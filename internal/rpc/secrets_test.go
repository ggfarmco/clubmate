package rpc_test

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
)

func TestRunBeginIsReachableFromAnAgentShellAndOnlyForItsOwnSession(t *testing.T) {
	t.Setenv("CLUBMATE_TEST_MODE", "1")
	h := testutil.NewHarness(t)
	ws := h.CreateWorkspace(t, "demo")
	agents := manifestJSON("agents", `{"commands":[{"id":"agents.sessions","title":"Sessions","hidden":true},{"id":"agents.lineage","title":"Lineage","hidden":true,"scope":"app"}]}`)
	agents = fmt.Sprintf(`%s,"echoResults":{"agents.sessions":[{"id":"agt_x","workspace":%q,"status":"running"},{"id":"agt_y","workspace":%q,"status":"running"}],"agents.lineage":{"workspace":%q,"chain":["agt_x"]}}}`, agents[:len(agents)-1], ws.ID, ws.ID, ws.ID)
	terminals := manifestJSON("terminals", `{"commands":[{"id":"terminals.instances","title":"Terminals","hidden":true}]}`)
	terminals = terminals[:len(terminals)-1] + `,"echoResults":{"terminals.instances":[{"id":"ses_1","caller":"tc_1"}]}}`
	h.Start(t, testutil.EchoPluginDirAs(t, agents, terminals), testutil.BuildPluginDir(t, "clubmate/plugins/secrets", "plugins/secrets/plugin.json"))
	testutil.Eventually(t, func() bool {
		for _, s := range h.Sup.Statuses() {
			if s.State != "running" {
				return false
			}
		}
		return true
	}, 10*time.Second)
	user := h.Client(t)
	run := func(id string, args any) map[string]any {
		return map[string]any{"id": id, "workspaceId": ws.ID, "args": args}
	}
	require.NoError(t, user.Call(t.Context(), "command.run", run("secrets.set", map[string]any{"name": "GH_TOKEN", "kind": "env", "value": "ghp_dummy_value_0123456789", "allWorkspaces": true, "policy": "auto"}), nil))
	token := func(plugin string, args map[string]any) string {
		var out struct{ Token string }
		require.NoError(t, h.PluginCallResult(t, plugin, "command.run", run("secrets.caller-token", args), &out))
		return out.Token
	}
	own := token("agents", map[string]any{"kind": "session", "id": "agt_x", "session": "agt_x"})
	other := token("agents", map[string]any{"kind": "session", "id": "agt_y", "session": "agt_y"})
	terminal := token("terminals", map[string]any{"kind": "terminal", "id": "tc_1"})
	conn := connectAs(t, h.Srv, rpc.Caller{PluginID: "agents", PID: os.Getppid()})
	require.NoError(t, conn.Call(t.Context(), "process.register", map[string]any{"workspaceId": ws.ID, "pid": os.Getpid(), "label": "Claude · repo", "agent": true}, nil))
	require.NoError(t, conn.Call(t.Context(), "process.sessions", map[string]any{"pid": os.Getpid(), "sessions": []string{"agt_x"}}, nil))
	shell, err := rpc.Dial(t.Context(), h.Dirs.CoreSocket())
	require.NoError(t, err)
	t.Cleanup(func() { shell.Close() })
	begin := func(token, caller string) (contract.SecretRun, error) {
		var out contract.SecretRun
		params := run("secrets.run-begin", contract.SecretRunBegin{Token: token, Secrets: []string{"GH_TOKEN"}, Argv: []string{"gh", "pr", "list"}, Path: "/opt/bin/gh", Cwd: "/work"})
		if caller != "" {
			params["caller"] = caller
		}
		err := shell.Call(t.Context(), "command.run", params, &out)
		return out, err
	}

	got, err := begin(own, "agt_x")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"GH_TOKEN": "ghp_dummy_value_0123456789"}, got.Env)
	for _, tt := range []struct{ name, token, caller, want string }{
		{"the token of another session", other, "agt_x", "belongs to another session"},
		{"the token of a user terminal", terminal, "agt_x", "belongs to another session"},
		{"the name of another session", other, "agt_y", "does not come from under the agent process"},
		{"no session", terminal, "", ""},
	} {
		got, err := begin(tt.token, tt.caller)
		require.Error(t, err, tt.name)
		assert.ErrorContains(t, err, tt.want, tt.name)
		assert.Empty(t, got.Env, tt.name)
	}
	assert.ErrorIs(t, shell.Call(t.Context(), "command.run", map[string]any{"id": "secrets.delete", "workspaceId": ws.ID, "caller": "agt_x", "args": map[string]any{"name": "GH_TOKEN"}}, nil), rpc.ErrDenied)
}
