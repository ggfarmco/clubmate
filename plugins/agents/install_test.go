package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/paths"
	"clubmate/pkg/contract"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/internal/agentsapi"
)

func TestAgentEnvDropsCoreAndPluginVars(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	defaults, err := paths.Defaults()
	require.NoError(t, err)
	custom := t.TempDir()
	t.Setenv("CLUBMATE_STATE_DIR", defaults.State)
	t.Setenv("CLUBMATE_RUNTIME_DIR", custom)
	for _, name := range []string{"CLUBMATE_PLUGIN_ID", "CLUBMATE_PLUGIN_STATE_DIR", "CLUBMATE_PLUGIN_RUNTIME_DIR", "CLUBMATE_FLAVOR", "CLUBMATE_RESOURCES"} {
		t.Setenv(name, "x")
	}

	env := agentEnv("prj_1")

	assert.Contains(t, env, "CLUBMATE_RUNTIME_DIR="+custom)
	assert.Contains(t, env, contract.WorkspaceEnv+"=prj_1")
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		assert.NotContains(t, []string{"CLUBMATE_STATE_DIR", "CLUBMATE_PLUGIN_ID", "CLUBMATE_PLUGIN_STATE_DIR", "CLUBMATE_PLUGIN_RUNTIME_DIR", "CLUBMATE_FLAVOR", "CLUBMATE_RESOURCES"}, name)
	}
}

func TestAgentEnvAppendsTools(t *testing.T) {
	res := t.TempDir()
	tools := filepath.Join(res, "tools")
	require.NoError(t, os.Mkdir(tools, 0o700))
	t.Setenv("CLUBMATE_RESOURCES", res)
	t.Setenv("PATH", "/a:"+tools+":/b")
	assert.Contains(t, agentEnv(""), "PATH=/a:/b:"+tools)
}

func TestChromeOnlyForSessionsTheUserStarted(t *testing.T) {
	a := &app{registry: newRegistry()}
	a.sessions["mine"] = newSession(record{ID: "mine"}, nil, true, nil)
	a.sessions["cron"] = newSession(record{ID: "cron", CronJob: "cj"}, nil, true, nil)

	assert.True(t, a.userStarted(record{ID: "c", lineage: lineage{ParentSession: "mine"}}))
	assert.False(t, a.userStarted(record{ID: "c", lineage: lineage{ParentSession: "cron"}}))
	assert.False(t, a.userStarted(record{ID: "c", lineage: lineage{ParentSession: "gone"}}))
	assert.False(t, a.userStarted(record{ID: "t", Trigger: "tr"}))
	assert.False(t, a.userStarted(record{ID: "s", StartedBy: "agt_x"}))
	assert.False(t, a.userStarted(record{ID: "g", Run: &agentsapi.Run{ID: "r"}}))
}

func TestLeanProfileForAgentStartedSessions(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"enabledPlugins":{"b@m":true,"off@m":false,"a@m":["x"]}}`), 0o600))
	assert.Equal(t, []string{"a@m", "b@m"}, userPlugins())

	for _, rec := range []record{{ID: "c", ParentSession: "p"}, {ID: "n", Run: &agentsapi.Run{ID: "r"}}, {ID: "g", GateFor: &gateFor{}}} {
		opts := sessionMeta(rec, "", selfParts{}, false, false).ClaudeCode.Options
		require.True(t, rec.lean(), rec.ID)
		leanOptions(&opts, userPlugins())
		assert.Equal(t, "1", opts.Env[advisorOffEnv], rec.ID)
		assert.Equal(t, &acp.ClaudeCodeSettings{EnabledPlugins: map[string]bool{"a@m": false, "b@m": false}, DisableClaudeAiConnectors: true}, opts.Settings, rec.ID)
		assert.True(t, opts.StrictMcpConfig, rec.ID)
	}

	byHand := sessionMeta(record{ID: "c", ParentSession: "p"}, "opus", selfParts{}, false, false).ClaudeCode.Options
	assert.Equal(t, "opus", byHand.Settings.AdvisorModel)
	assert.NotContains(t, byHand.Env, advisorOffEnv)

	for _, rec := range []record{{ID: "top"}, {ID: "aside", ParentSession: "p", Aside: &asideInfo{Kept: true}}, {ID: "voice", ParentSession: "p", SystemPrompt: "serve"}} {
		assert.False(t, rec.lean(), rec.ID)
		assert.NotContains(t, sessionMeta(rec, "", selfParts{}, false, false).ClaudeCode.Options.Env, advisorOffEnv, rec.ID)
	}
}

func TestLeanSessionGetsClubmateMCPWhenRegistered(t *testing.T) {
	own := []acp.McpServer{{Name: mcpName, Command: "clubmate"}}
	p := &agentProc{launch: launch{registered: true}, mcp: own}
	assert.Empty(t, p.mcpFor(record{ID: "top"}))
	assert.Equal(t, own, p.mcpFor(record{ID: "c", ParentSession: "p"}))
}

func TestMcpEnvAddsTheSessionToEachServer(t *testing.T) {
	own := []acp.McpServer{{Name: mcpName, Command: "clubmate", Env: []acp.EnvVariable{{Name: contract.WorkspaceEnv, Value: "prj_1"}, {Name: agentSessionEnv, Value: "old"}}}}

	got := withMcpEnv(own, map[string]string{agentSessionEnv: "agt_1"})

	assert.Equal(t, []acp.EnvVariable{{Name: contract.WorkspaceEnv, Value: "prj_1"}, {Name: agentSessionEnv, Value: "agt_1"}}, got[0].Env)
	assert.Equal(t, "old", own[0].Env[1].Value)
}
