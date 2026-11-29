package main_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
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
		Models:  []map[string]string{{"value": "gpt-a", "label": "A"}, {"value": "gpt-b", "label": "B"}},
		Efforts: []map[string]string{{"value": "low", "label": "Low"}, {"value": "high", "label": "High"}},
		Modes:   []map[string]string{}}
	assert.Equal(t, want, f.models(t, workspace, "codex"))

	f.restartPlugin(t, workspace)

	assert.Equal(t, want, f.models(t, workspace, "codex"))
}

func TestCatalogUnknownAgentEmpty(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	workspace := f.workspace(t, newRepo(t))

	got := f.models(t, workspace, "codex")

	assert.Equal(t, catalogRow{Agent: "codex", Label: "Codex", State: "not installed", Models: []map[string]string{}, Efforts: []map[string]string{}, Modes: []map[string]string{}}, got)
}

func TestGraphNodeAgent(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".clubmate", "graphs"), 0o755))
	write(t, filepath.Join(repo, ".clubmate", "graphs", "solo.json"), `{"title":"Solo","nodes":[{"id":"one","role":"One","start":true,"prompt":"done","agent":"codex"}],"edges":[]}`)
	f := startCodex(t, map[string]any{"prompt": []map[string]any{{"echo": true}}})
	workspace := f.workspace(t, repo)
	testutil.Eventually(t, func() bool { return f.run(t, workspace, "agents.graph-list", map[string]any{}, nil) == nil }, restartWait)
	var run struct {
		Nodes []struct {
			Session string `json:"session"`
		} `json:"nodes"`
	}

	require.NoError(t, f.run(t, workspace, "agents.graph-run", map[string]any{"graph": "solo"}, &run))

	require.Len(t, run.Nodes, 1)
	assert.Equal(t, "codex", f.waitStatus(t, workspace, run.Nodes[0].Session, "done").Agent)
}
