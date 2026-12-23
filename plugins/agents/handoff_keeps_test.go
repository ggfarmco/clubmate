package main_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandoffKeepsThePickedModelAndTheFinishMode(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{
		"configs": []map[string]any{
			{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": "default", "options": []map[string]string{{"value": "default", "name": "Default"}, {"value": "sonnet", "name": "Sonnet"}, {"value": "opus", "name": "Opus"}}},
		},
	})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{"model": "sonnet", "prompt": "review"}).Session
	f.waitStatus(t, workspace, kid, "done")
	require.NoError(t, f.run(t, workspace, "agents.config", map[string]any{"session": kid, "id": "model", "value": "opus"}, nil))
	require.NoError(t, f.run(t, workspace, "agents.config", map[string]any{"session": kid, "id": "finish", "value": "merge"}, nil))

	next := f.waitStatus(t, workspace, f.handoff(t, workspace, kid), "done")

	assert.Equal(t, "merge", next.Finish)
	f.waitCall(t, "session/set_config_option", func(c fakeCall) bool {
		return string(c.Params) == `{"sessionId":"`+next.AgentSessionID+`","configId":"model","value":"opus"}`
	})
}
