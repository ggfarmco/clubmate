package main_test

import (
	"path/filepath"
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
	f.fire(t, "", "agents.settings", "agentPick/codex", "agentPick", "codex")

	f.restartPlugin(t, ws)
	assert.Equal(t, "codex", f.startsWith(t, ws, map[string]any{}))
	assert.Equal(t, "claude", f.startsWith(t, ws, map[string]any{"model": "opus"}))
	assert.Equal(t, "codex", f.isDefault(t, ws, map[string]any{}))
	assert.Equal(t, "claude", f.isDefault(t, ws, map[string]any{"for": "job"}))

	var parent, child startReply
	require.NoError(t, f.run(t, ws, "agents.new", map[string]any{"agent": "claude"}, &parent))
	require.NoError(t, f.runAs(t, ws, parent.Session, "agents.new", map[string]any{"kind": "spike", "size": "S", "userStart": true}, &child))
	assert.Equal(t, "claude", f.session(t, ws, child.Session).Agent)
}

func (f *fixture) waitFirst(t *testing.T, workspace, title string) sdui.Node {
	t.Helper()
	return f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		return len(cardsOf(n, "empty")) > 0 && cardsOf(n, "empty")[0].Props["title"] == title
	})
}

func TestTheFirstScreenStartsCodexWithoutAClaudeLogin(t *testing.T) {
	t.Parallel()
	setup := filepath.Join(t.TempDir(), "setup")
	write(t, setup, "signed_out")
	f := startEnv(t, []string{fakeCodex(t), "CLUBMATE_AGENTS_SETUP=@" + setup, "CLUBMATE_AGENTS_SETUP_FIX=sleep 60"}, map[string]any{})
	ws := f.workspace(t, newRepo(t))
	f.waitFirst(t, ws, "Start with Claude or Codex")
	f.fire(t, ws, "agents.main", "main/first/signIn", "first", nil)
	f.waitFirst(t, ws, "Finish signing in to Claude")
	f.fire(t, ws, "agents.main", "main/first/start/codex", "first", nil)
	testutil.Eventually(t, func() bool {
		var list []record
		return f.run(t, ws, "agents.sessions", map[string]any{}, &list) == nil && len(list) == 1 && list[0].Agent == "codex"
	}, wait)
	var out struct{ State string }
	require.NoError(t, f.run(t, "", "agents.setup", map[string]any{}, &out))
	assert.Equal(t, "ok", out.State)
	f.waitAgentState(t, ws, "claude", "sign in")
}
