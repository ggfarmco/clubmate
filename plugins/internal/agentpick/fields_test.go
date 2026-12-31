package agentpick_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
)

func TestAModelPickedUnderDefaultRunsInTheAgentWhoseListWasShown(t *testing.T) {
	cat := agentpick.Catalog{Agents: []agentpick.Agent{{Agent: "claude", Default: true}, {Agent: "codex"}}}.
		StartedBy("agt_1", []agentsapi.Session{{ID: "agt_1", Agent: "codex"}})
	values := map[string]string{"agent": "default", "model.default": "astra", "effort.default": "default"}
	for key, value := range agentpick.FormValue(cat) {
		values[key] = value.(string)
	}

	got, err := agentpick.FormPick(values, agentpick.Pick{})
	require.NoError(t, err)
	assert.Equal(t, agentpick.Pick{Agent: "codex", Model: "astra"}, got)

	untouched, err := agentpick.FormPick(values, agentpick.Pick{Model: "astra"})
	require.NoError(t, err)
	assert.Equal(t, agentpick.Pick{Model: "astra"}, untouched)
}
