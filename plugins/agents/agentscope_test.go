package main_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func startCodex(t *testing.T, script map[string]any, dirs ...string) *fixture {
	t.Helper()
	script["profile"] = "codex"
	return startEnv(t, []string{"CLUBMATE_AGENTS_COMMAND_CODEX=" + testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakeagent")}, script, dirs...)
}

func (f *fixture) newCodex(t *testing.T, workspace string) string {
	t.Helper()
	var out struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"agent": "codex"}, &out))
	require.NotEmpty(t, out.Session)
	return out.Session
}

func processEnv(t *testing.T, c fakeCall) map[string]string {
	t.Helper()
	var env map[string]string
	require.NoError(t, json.Unmarshal(c.Params, &env))
	return env
}

func TestPerSessionProcessEnv(t *testing.T) {
	t.Parallel()
	f := startCodex(t, map[string]any{})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	require.NoError(t, f.run(t, workspace, "agents.gate-add", map[string]any{"repo": repo}, nil))
	a, b := f.newCodex(t, workspace), f.newCodex(t, workspace)
	f.waitStarted(t, workspace, a)
	f.waitStarted(t, workspace, b)

	envs := f.calls(t, "env")

	require.Len(t, envs, 2)
	assert.NotEqual(t, envs[0].PID, envs[1].PID)
	var sessions []string
	for _, c := range envs {
		env := processEnv(t, c)
		sessions = append(sessions, env["CLUBMATE_AGENT_SESSION"])
		assert.Equal(t, "core.hooksPath", env["GIT_CONFIG_KEY_0"])
		assert.Contains(t, env["CLUBMATE_LAND_PROTECT"], "refs/heads/main")
	}
	assert.ElementsMatch(t, []string{a, b}, sessions)
}

func TestProcessExitEndsPrompt(t *testing.T) {
	t.Parallel()
	f := startCodex(t, map[string]any{"prompt": []map[string]any{{"exit": 3}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newCodex(t, workspace)

	f.prompt(t, workspace, session, "go")

	assert.Contains(t, f.waitStatus(t, workspace, session, "error").Error, "agent exited")
}

func TestRestartCodexSessions(t *testing.T) {
	t.Parallel()
	f := startCodex(t, map[string]any{"resume": true, "rollouts": t.TempDir(), "prompt": []map[string]any{{"echo": true}}})
	workspace := f.workspace(t, newRepo(t))
	prompted, fresh := f.newCodex(t, workspace), f.newCodex(t, workspace)
	f.prompt(t, workspace, prompted, "one")
	stored := f.waitStatus(t, workspace, prompted, "done").AgentSessionID
	f.waitStarted(t, workspace, fresh)
	before := f.session(t, workspace, fresh).AgentSessionID

	f.restartPlugin(t, workspace)
	f.prompt(t, workspace, prompted, "two")
	f.prompt(t, workspace, fresh, "three")

	assert.Equal(t, stored, f.waitStatus(t, workspace, prompted, "done").AgentSessionID)
	after := f.waitStatus(t, workspace, fresh, "done").AgentSessionID
	assert.NotEqual(t, before, after)
	resumed := f.waitCall(t, "session/resume", func(fakeCall) bool { return true })
	var params struct {
		SessionID string `json:"sessionId"`
	}
	require.NoError(t, json.Unmarshal(resumed.Params, &params))
	assert.Equal(t, stored, params.SessionID)
	assert.Len(t, f.calls(t, "session/resume"), 1)
}

func TestStoredDefaultsStayWithTheirAgent(t *testing.T) {
	t.Parallel()
	f := startCodex(t, map[string]any{"configs": []map[string]any{
		{"id": "effort", "name": "Effort", "category": "thought_level", "type": "select", "currentValue": "low", "options": []map[string]string{{"value": "low", "name": "Low"}, {"value": "high", "name": "High"}}},
	}})
	workspace := f.workspace(t, newRepo(t))
	first := f.newSession(t, workspace)
	f.waitStarted(t, workspace, first)
	require.NoError(t, f.run(t, workspace, "agents.config", map[string]any{"session": first, "id": "effort", "value": "high"}, nil))

	codex := f.newCodex(t, workspace)
	f.waitStarted(t, workspace, codex)
	claude := f.newSession(t, workspace)
	f.waitStarted(t, workspace, claude)

	sets := func(session string) bool {
		id := f.session(t, workspace, session).AgentSessionID
		return slices.ContainsFunc(f.calls(t, "session/set_config_option"), func(c fakeCall) bool { return strings.Contains(string(c.Params), `"sessionId":"`+id+`"`) })
	}
	testutil.Eventually(t, func() bool { return sets(claude) }, wait)
	assert.False(t, sets(codex))
}

func TestStaleGateEnvRestartsCodexProcess(t *testing.T) {
	t.Parallel()
	f := startCodex(t, map[string]any{"resume": true, "rollouts": t.TempDir(), "prompt": []map[string]any{{"echo": true}}})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	session := f.newCodex(t, workspace)
	f.prompt(t, workspace, session, "one")
	stored := f.waitStatus(t, workspace, session, "done").AgentSessionID
	require.NotContains(t, processEnv(t, f.calls(t, "env")[0]), "CLUBMATE_LAND_PROTECT")

	require.NoError(t, f.run(t, workspace, "agents.gate-add", map[string]any{"repo": repo}, nil))
	f.prompt(t, workspace, session, "two")

	assert.Equal(t, stored, f.waitStatus(t, workspace, session, "done").AgentSessionID)
	envs := f.calls(t, "env")
	require.Len(t, envs, 2)
	assert.Contains(t, processEnv(t, envs[1])["CLUBMATE_LAND_PROTECT"], "refs/heads/main")
	f.waitCall(t, "session/resume", func(fakeCall) bool { return true })
}

func TestSessionEnvCarriesSecretsCaller(t *testing.T) {
	t.Parallel()
	const secrets = `{"id":"secrets","name":"Secrets","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"secrets.caller-token","title":"t","hidden":true}]},"echoResults":{"secrets.caller-token":{"token":"cst_test"}}}`
	f := startCodex(t, map[string]any{}, testutil.EchoPluginDirAs(t, secrets))
	workspace := f.workspace(t, newRepo(t))

	codex := f.newCodex(t, workspace)
	f.waitStarted(t, workspace, codex)
	claude := f.newSession(t, workspace)
	f.waitStarted(t, workspace, claude)

	assert.Equal(t, "cst_test", processEnv(t, f.calls(t, "env")[0])["CLUBMATE_SECRETS_CALLER"])
	news := f.calls(t, "session/new")
	assert.Contains(t, string(news[len(news)-1].Params), `"CLUBMATE_SECRETS_CALLER":"cst_test"`)
	calls := testutil.EchoCalls[map[string]string](t, f.h, "secrets.caller-token", 2)
	assert.Equal(t, map[string]string{"kind": "session", "id": claude, "session": claude}, calls[len(calls)-1])
}
