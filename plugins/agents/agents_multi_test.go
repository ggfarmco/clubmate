package main_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func twoModeScript() map[string]any {
	return map[string]any{
		"modes":  map[string]any{"currentModeId": "default", "availableModes": []map[string]string{{"id": "default", "name": "Manual"}, {"id": "plan", "name": "Plan"}}},
		"prompt": []map[string]any{{"echo": true}},
	}
}

func TestChildOtherAgentSkipsInherit(t *testing.T) {
	t.Parallel()
	f := startCodex(t, twoModeScript())
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "orchestrate")
	f.waitStatus(t, workspace, parent, "done")
	require.NoError(t, f.run(t, workspace, "agents.mode", map[string]any{"session": parent, "mode": "plan"}, nil))

	same := f.newChild(t, workspace, parent, map[string]any{"prompt": "a"}).Session
	other := f.newChild(t, workspace, parent, map[string]any{"agent": "codex", "prompt": "b"}).Session

	assert.Equal(t, "plan", f.waitStatus(t, workspace, same, "done").Mode)
	assert.Equal(t, "default", f.waitStatus(t, workspace, other, "done").Mode)
}

func TestToolCallGateRefusesUngatedAgent(t *testing.T) {
	t.Parallel()
	f := startCodex(t, map[string]any{})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	f.addContainsGate(t, workspace, repo, "Bash", "rm")

	err := f.run(t, workspace, "agents.new", map[string]any{"agent": "codex"}, nil)

	assert.ErrorContains(t, err, "Codex can't run here: this repo has Tool call gates")
}
