package codex

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/agent"
	"clubmate/plugins/internal/agentsapi"
)

func TestCodexLaunchDropsKeysAndKeepsSessionEnvInTheShell(t *testing.T) {
	in := agent.LaunchInput{Command: "/bin/fake", Env: []string{"OPENAI_API_KEY=a", "CODEX_API_KEY=b", "HOME=/h", ConfigEnv + `={"model":"m"}`}, SessionEnv: map[string]string{"CLUBMATE_AGENT_SESSION": "agt_1", "GIT_CONFIG_KEY_0": "core.hooksPath"}}

	l, err := New().Launch(context.Background(), in)
	require.NoError(t, err)

	assert.Equal(t, agent.PerSession, New().Scope())
	assert.Equal(t, []string{"/bin/fake"}, l.Argv)
	assert.False(t, slices.ContainsFunc(l.Env, func(kv string) bool {
		return strings.HasPrefix(kv, "OPENAI_API_KEY=") || strings.HasPrefix(kv, "CODEX_API_KEY=")
	}))
	assert.Contains(t, l.Env, "CLUBMATE_AGENT_SESSION=agt_1")
	i := slices.IndexFunc(l.Env, func(kv string) bool { return strings.HasPrefix(kv, ConfigEnv+"=") })
	require.GreaterOrEqual(t, i, 0)
	var config map[string]any
	require.NoError(t, json.Unmarshal([]byte(strings.TrimPrefix(l.Env[i], ConfigEnv+"=")), &config))
	assert.Equal(t, map[string]any{"model": "m", "shell_environment_policy": map[string]any{"set": map[string]any{"CLUBMATE_AGENT_SESSION": "agt_1", "GIT_CONFIG_KEY_0": "core.hooksPath"}}}, config)
}

func TestCodexCan(t *testing.T) {
	assert.Equal(t, agentsapi.Can{Finish: true}, agent.Can(New()))
}
