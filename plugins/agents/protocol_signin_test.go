package main_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const authFail = "Authentication required"

func (f *fixture) agentState(t *testing.T, workspace, agent string) string {
	t.Helper()
	var out struct {
		Agents []struct {
			Agent string `json:"agent"`
			State string `json:"state"`
		} `json:"agents"`
	}
	require.NoError(t, f.run(t, workspace, "agents.models", map[string]any{"agent": agent}, &out))
	require.Len(t, out.Agents, 1)
	return out.Agents[0].State
}

func (f *fixture) waitAgentState(t *testing.T, workspace, agent, want string) {
	t.Helper()
	got := ""
	require.True(t, testutil.Poll(func() bool {
		got = f.agentState(t, workspace, agent)
		return got == want
	}, wait), "%s is %q, want %q", agent, got, want)
}

func signInScript(t *testing.T) map[string]any {
	t.Helper()
	authFile := filepath.Join(t.TempDir(), "auth")
	require.NoError(t, os.WriteFile(authFile, []byte("ok"), 0o600))
	return map[string]any{
		"authFile": authFile, "resume": true,
		"prompt": []map[string]any{{"match": "refuse", "code": -32000, "fail": authFail}},
	}
}

const loginCLI = `#!/bin/sh
cd "$(dirname "$0")"
state=$(cat state)
if [ "$1" = auth ]; then
  echo status >>log
  [ "$state" = out ] && echo '{"loggedIn":false}' && exit 1
  echo "{\"loggedIn\":true,\"loginExpiresAt\":\"$state\"}"
  exit
fi
echo ping >>log
[ "$state" = good ] && echo '{"is_error":false}' && exit
echo '{"is_error":true,"api_error_status":401}'
exit 1
`

func fakeLoginCLI(t *testing.T) (env []string, set func(state string), asked func(word string) int) {
	t.Helper()
	dir := t.TempDir()
	set = func(state string) { write(t, filepath.Join(dir, "state"), state) }
	set("out")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "cli"), []byte(loginCLI), 0o700))
	return []string{"CLUBMATE_AGENTS_LOGIN_CLI=" + filepath.Join(dir, "cli"), "CLUBMATE_AGENTS_LOGIN_EVERY=100ms"}, set, func(word string) int {
		data, _ := os.ReadFile(filepath.Join(dir, "log"))
		return strings.Count(string(data), word+"\n")
	}
}

func TestALoginInATerminalEndsTheSignInWait(t *testing.T) {
	t.Parallel()
	env, set, asked := fakeLoginCLI(t)
	f := startEnv(t, env, signInScript(t))
	ws := f.workspace(t, newRepo(t))
	id := f.newSession(t, ws)
	f.waitStarted(t, ws, id)
	require.Zero(t, asked("status"), "nobody waits")
	f.prompt(t, ws, id, "refuse")
	f.waitStatus(t, ws, id, "error")
	testutil.Eventually(t, func() bool { return asked("status") > 2 }, wait)
	require.Zero(t, asked("ping"))

	set("dead")
	testutil.Eventually(t, func() bool { return asked("ping") > 0 }, wait)
	seen := asked("status")
	testutil.Eventually(t, func() bool { return asked("status") > seen+3 }, wait)
	require.Equal(t, 1, asked("ping"))
	require.Equal(t, "sign in", f.agentState(t, ws, "claude"))
	require.Len(t, f.calls(t, "session/prompt"), 1)

	f.restartPlugin(t, ws)
	f.waitAgentState(t, ws, "claude", "sign in")

	set("good")
	f.waitStatus(t, ws, id, "done")
	f.waitAgentState(t, ws, "claude", "ready")
	require.Len(t, f.calls(t, "session/prompt"), 2)
}
