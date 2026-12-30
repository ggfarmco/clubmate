package main_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

type startReply struct {
	Session string `json:"session"`
	Kept    bool   `json:"kept"`
}

func fakeCodex(t *testing.T) string {
	t.Helper()
	return "CLUBMATE_AGENTS_COMMAND_CODEX=" + testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakeagent")
}

func (f *fixture) startsWith(t *testing.T, workspace string, args map[string]any) string {
	t.Helper()
	var out startReply
	require.NoError(t, f.run(t, workspace, "agents.new", args, &out))
	return f.session(t, workspace, out.Session).Agent
}

func (f *fixture) isDefault(t *testing.T, workspace string, args map[string]any) string {
	t.Helper()
	var out struct {
		Agents []struct {
			Agent     string `json:"agent"`
			IsDefault bool   `json:"isDefault"`
		} `json:"agents"`
	}
	require.NoError(t, f.run(t, workspace, "agents.models", args, &out))
	for _, a := range out.Agents {
		if a.IsDefault {
			return a.Agent
		}
	}
	return ""
}

func TestThePickedAgentStartsTheUsersSessionsAlsoAfterARestart(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{fakeCodex(t)}, map[string]any{"resume": true})
	ws := f.workspace(t, newRepo(t))
	page, err := f.h.ScreenClient(t).Open(t.Context(), "", "agents.settings", nil)
	require.NoError(t, err)
	asks := act(t, page, "agentPick/codex", "agentPick", "codex")
	assert.Equal(t, "claude", f.isDefault(t, ws, map[string]any{}))

	// The roles that are Auto go to another provider, so the pick counts only after a yes.
	require.NotNil(t, asks.Nav)
	form, err := f.h.ScreenClient(t).Open(t.Context(), "", "agents.settings", asks.Nav.Push.Params)
	require.NoError(t, err)
	var question sdui.Node
	form.Look(func(w *testutil.ScreenWindow) { question, _ = w.Node("role-form") })
	act(t, form, question.ID, "role-confirm", question.On[sdui.OnSubmit].Value)

	f.restartPlugin(t, ws)
	assert.Equal(t, "codex", f.startsWith(t, ws, map[string]any{}))
	assert.Equal(t, "codex", f.isDefault(t, ws, map[string]any{}))
	assert.Equal(t, "codex", f.isDefault(t, ws, map[string]any{"for": "job"}))

	var parent, child startReply
	require.NoError(t, f.run(t, ws, "agents.new", map[string]any{"agent": "claude"}, &parent))
	require.NoError(t, f.runAs(t, ws, parent.Session, "agents.new", map[string]any{"kind": "spike", "size": "S", "userStart": true}, &child))
	assert.Equal(t, "claude", f.session(t, ws, child.Session).Agent)
}
