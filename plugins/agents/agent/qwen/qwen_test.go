package qwen

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/agent"
	"clubmate/plugins/internal/agentsapi"
)

func TestQwenLaunchDropsOpenAIVarsAndWritesDefaults(t *testing.T) {
	dir := t.TempDir()
	in := agent.LaunchInput{StateDir: dir, Command: "/bin/fake", Env: []string{"OPENAI_API_KEY=a", "OPENAI_BASE_URL=https://api.openai.com/v1", "HOME=/h"}, SessionEnv: map[string]string{"CLUBMATE_AGENT_SESSION": "agt_1"}}

	l, err := New().Launch(context.Background(), in)
	require.NoError(t, err)

	assert.Equal(t, []string{"/bin/fake"}, l.Argv)
	assert.False(t, slices.ContainsFunc(l.Env, func(kv string) bool { return strings.HasPrefix(kv, "OPENAI_") }))
	assert.Contains(t, l.Env, "CLUBMATE_AGENT_SESSION=agt_1")
	path := filepath.Join(dir, Dir, defaultsFile)
	assert.Contains(t, l.Env, DefaultsEnv+"="+path)
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Equal(t, map[string]any{"generationConfig": map[string]any{"contextWindowSize": float64(ContextWindow)}}, got["model"])
}

func TestQwenEndpointFromEnvAndArgs(t *testing.T) {
	url, model := endpoint([]string{BaseURLEnv + "=http://h:9/v1/", ModelEnv + "=m"})
	assert.Equal(t, "http://h:9/v1", url)
	assert.Equal(t, "m", model)

	url, model = endpoint(nil)
	assert.Equal(t, []string{"--acp", "--auth-type", "openai", "--openai-base-url", DefaultURL, "--openai-api-key", localKey, "--model", DefaultModel, "--approval-mode", "auto-edit"}, Args(url, model))
}

func TestQwenLaunchRefusesWithoutAServer(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()

	_, err := New().Launch(context.Background(), agent.LaunchInput{StateDir: t.TempDir(), Env: []string{BaseURLEnv + "=" + down.URL}})

	var se ServerError
	require.ErrorAs(t, err, &se)
	assert.Contains(t, err.Error(), "mirai server --model "+DefaultModel)
}

func TestQwenSessionAndCan(t *testing.T) {
	p := New().Session(agent.SessionInput{RecordID: "agt_1", SystemText: "x", GitCommonDir: "/r/.git"})

	assert.Equal(t, agent.SessionParams{McpEnv: map[string]string{"CLUBMATE_AGENT_SESSION": "agt_1"}}, p)
	assert.Equal(t, agentsapi.Can{Finish: true}, agent.Can(New()))
	assert.Equal(t, agent.PerSession, New().Scope())
}
