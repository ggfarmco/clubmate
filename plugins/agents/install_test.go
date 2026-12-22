package main

import (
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
	assert.Equal(t, []acp.EnvVariable{{Name: "CLUBMATE_RUNTIME_DIR", Value: custom}}, coreDirs())
	assert.Contains(t, env, contract.WorkspaceEnv+"=prj_1")
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		assert.NotContains(t, []string{"CLUBMATE_STATE_DIR", "CLUBMATE_PLUGIN_ID", "CLUBMATE_PLUGIN_STATE_DIR", "CLUBMATE_PLUGIN_RUNTIME_DIR", "CLUBMATE_FLAVOR", "CLUBMATE_RESOURCES"}, name)
	}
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

func TestMcpEnvAddsTheSessionToEachServer(t *testing.T) {
	own := []acp.McpServer{{Name: mcpName, Command: "clubmate", Env: []acp.EnvVariable{{Name: contract.WorkspaceEnv, Value: "prj_1"}, {Name: agentSessionEnv, Value: "old"}}}}

	got := withMcpEnv(own, map[string]string{agentSessionEnv: "agt_1"})

	assert.Equal(t, []acp.EnvVariable{{Name: contract.WorkspaceEnv, Value: "prj_1"}, {Name: agentSessionEnv, Value: "agt_1"}}, got[0].Env)
	assert.Equal(t, "old", own[0].Env[1].Value)
}
