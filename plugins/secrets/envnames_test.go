package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
)

func TestEnvNamesOnlyFromAgents(t *testing.T) {
	e := newEnv(t)
	e.set("GH_TOKEN", pastedValue)
	e.set("DB_DEV", "postgres://dummy", map[string]any{"env": "DATABASE_URL"})
	e.set("DB_PROD", "postgres://dummy2", map[string]any{"env": "DATABASE_URL"})
	require.NoError(t, e.user("secrets.set", map[string]any{"name": "NOTARY", "kind": "reference", "target": "release", "allWorkspaces": true}, nil))

	var reply map[string][]string
	require.NoError(t, e.run(pluginsdk.CommandRun{ID: "secrets.env-names", Via: "agents"}, map[string]any{}, &reply))
	assert.Equal(t, map[string][]string{"names": {"DATABASE_URL", "GH_TOKEN"}}, reply)
	for _, cmd := range []pluginsdk.CommandRun{{}, {Via: "voice"}, {Caller: "agt_1", Agent: true}, {Via: "agents", Agent: true}} {
		cmd.ID = "secrets.env-names"
		require.ErrorIs(t, e.run(cmd, map[string]any{}, nil), errPluginOnly)
	}
}

func TestImportFromTheEnvironmentNeverShowsTheValue(t *testing.T) {
	t.Setenv("GH_TOKEN", pastedValue)
	t.Setenv("LINEAR_API_KEY", "")
	e := newEnv(t)
	require.NoError(t, e.run(pluginsdk.CommandRun{ID: "secrets.env-names", Via: "agents"}, map[string]any{"kept": []any{map[string]any{"agent": "Claude", "names": []string{"AWS_*"}}}}, nil))
	e.set("AWS_PROFILE", "dummy-profile")
	e.shows("Claude keeps it for its own sign-in")
	assert.Contains(t, e.tree(), "import/GH_TOKEN")
	assert.NotContains(t, e.tree(), "import/LINEAR_API_KEY")

	require.NoError(t, e.ui(actImport, "import/GH_TOKEN", nil))
	assert.Contains(t, e.tree(), "from the environment")
	e.node()
	require.Error(t, e.ui(actImport, "import/HOME", nil))
	require.NoError(t, e.ui(actSave, e.sheet(), map[string]any{"name": "GITHUB", "env": "GH_TOKEN", "works": "all", "policy": "session"}))
	e.shows(`"id":"GITHUB"`)
	assert.Equal(t, pastedValue, e.value("GITHUB"))
	assert.NotContains(t, e.tree(), "import/GH_TOKEN")
	assert.NotContains(t, e.tree(), pastedValue)
}
