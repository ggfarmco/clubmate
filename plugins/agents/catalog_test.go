package main_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type catalogRow struct {
	Agent   string              `json:"agent"`
	Label   string              `json:"label"`
	State   string              `json:"state"`
	Models  []map[string]string `json:"models"`
	Efforts []map[string]string `json:"efforts"`
	Modes   []map[string]string `json:"modes"`
	Default string              `json:"default"`
}

func (f *fixture) models(t *testing.T, workspace, agent string) catalogRow {
	t.Helper()
	var out struct {
		Agents []catalogRow `json:"agents"`
	}
	require.NoError(t, f.run(t, workspace, "agents.models", map[string]any{"agent": agent}, &out))
	require.Len(t, out.Agents, 1)
	return out.Agents[0]
}

func TestCatalogFromSessionNewSurvivesRestart(t *testing.T) {
	t.Parallel()
	f := startCodex(t, map[string]any{"configs": []map[string]any{
		{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": "gpt-a", "options": []map[string]string{{"value": "gpt-a", "name": "A"}, {"value": "gpt-b", "name": "B"}}},
		{"id": "reasoning_effort", "name": "Effort", "category": "thought_level", "type": "select", "currentValue": "high", "options": []map[string]string{{"value": "low", "name": "Low"}, {"value": "high", "name": "High"}}},
	}})
	workspace := f.workspace(t, newRepo(t))
	f.waitStarted(t, workspace, f.newCodex(t, workspace))
	want := catalogRow{Agent: "codex", Label: "Codex", State: "ready", Default: "gpt-a",
		Models:  []map[string]string{{"value": "gpt-a", "label": "A", "short": "a"}, {"value": "gpt-b", "label": "B", "short": "b"}},
		Efforts: []map[string]string{{"value": "low", "label": "Low"}, {"value": "high", "label": "High"}},
		Modes:   []map[string]string{}}
	assert.Equal(t, want, f.models(t, workspace, "codex"))

	f.restartPlugin(t, workspace)

	assert.Equal(t, want, f.models(t, workspace, "codex"))
}

func TestAgentListWordsDefaultAndGatedRepo(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	var out struct {
		Agents []struct {
			Agent     string `json:"agent"`
			Word      string `json:"word"`
			IsDefault bool   `json:"isDefault"`
			Blocked   string `json:"blocked"`
		} `json:"agents"`
	}
	require.NoError(t, f.run(t, workspace, "agents.models", map[string]any{"root": repo}, &out))
	require.Len(t, out.Agents, 2)
	require.Empty(t, out.Agents[1].Blocked)

	f.addContainsGate(t, workspace, repo, "Bash", "rm")

	caller := f.newSession(t, workspace)
	require.NoError(t, f.runAs(t, workspace, caller, "agents.models", map[string]any{"root": repo}, &out))

	require.Len(t, out.Agents, 3)
	assert.Equal(t, "claude", out.Agents[0].Agent)
	assert.True(t, out.Agents[0].IsDefault)
	assert.Empty(t, out.Agents[0].Blocked)
	assert.Equal(t, "default", out.Agents[0].Word)
	assert.Equal(t, "codex", out.Agents[1].Agent)
	assert.False(t, out.Agents[1].IsDefault)
	assert.Equal(t, "can't run here", out.Agents[1].Word)
	assert.Equal(t, "Codex can't run here: this repo has Tool call gates", out.Agents[1].Blocked)
	assert.Equal(t, "qwen", out.Agents[2].Agent)
	assert.Equal(t, "Qwen (local) can't run here: this repo has Tool call gates", out.Agents[2].Blocked)

	require.NoError(t, f.run(t, workspace, "agents.models", map[string]any{"root": repo}, &out))
	assert.Len(t, out.Agents, 2)
	require.NoError(t, f.runAs(t, workspace, caller, "agents.models", map[string]any{"root": repo}, &out))
	assert.Len(t, out.Agents, 3)
}
