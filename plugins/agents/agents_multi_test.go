package main_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

func twoModeScript() map[string]any {
	return map[string]any{
		"modes":  map[string]any{"currentModeId": "default", "availableModes": []map[string]string{{"id": "default", "name": "Manual"}, {"id": "plan", "name": "Plan"}}},
		"prompt": []map[string]any{{"echo": true}},
	}
}

func TestChildDefaultsToCallerAgent(t *testing.T) {
	t.Parallel()
	f := startCodex(t, map[string]any{})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newCodex(t, workspace)

	kid := f.newChild(t, workspace, parent, map[string]any{}).Session

	assert.Equal(t, "codex", f.session(t, workspace, kid).Agent)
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

func TestClaudeOnlyArgsRefused(t *testing.T) {
	t.Parallel()
	f := startCodex(t, map[string]any{})
	workspace := f.workspace(t, newRepo(t))

	for arg, value := range map[string]any{"disallowedTools": []string{"Bash"}, "mode": "plan"} {
		params := map[string]any{"id": "agents.new", "workspaceId": workspace, "args": map[string]any{"agent": "codex", arg: value}}
		assert.ErrorContains(t, f.h.PluginCall(t, "voice", "command.run", params), "invalid_params: "+arg+" is only for claude")
	}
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

func TestAutoWithoutArms(t *testing.T) {
	t.Parallel()
	f := startCodex(t, map[string]any{})
	workspace := f.workspace(t, newRepo(t))
	var out struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"agent": "codex", "model": "auto"}, &out))

	var rows []map[string]json.RawMessage
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &rows))
	require.Len(t, rows, 1)
	assert.JSONEq(t, `{"armBy":"default"}`, string(rows[0]["exp"]))
	assert.Empty(t, f.session(t, workspace, out.Session).StartModel)
}

func TestGateReviewerIsClaude(t *testing.T) {
	t.Parallel()
	release := filepath.Join(t.TempDir(), "release")
	f := startCodex(t, map[string]any{"prompt": []map[string]any{{"match": "Clubmate land review", "wait": release}}}, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	require.NoError(t, f.run(t, workspace, "agents.gate-add", map[string]any{"repo": repo}, nil))
	var lander struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"agent": "codex", "finish": "merge"}, &lander))
	g := gateSetup{f: f, repo: repo, workspace: workspace, lander: lander.Session, worktree: filepath.Join(repo, ".worktrees", "feat"), release: release}
	git(t, repo, "worktree", "add", "-q", "-b", "feat", g.worktree)
	g.commit(t, "b.go", "two\n")

	require.ErrorContains(t, g.land(t), "review pending")

	assert.Equal(t, "claude", g.reviewer(t).Agent)
}

func TestNewSessionWithStartsThePickedAgent(t *testing.T) {
	t.Parallel()
	f := startCodex(t, map[string]any{})
	workspace := f.workspace(t, newRepo(t))
	listed := func(n sdui.Node) bool {
		return slices.ContainsFunc(cardsOf(n, "list"), func(l sdui.Node) bool { return l.ID == "newWith/list" })
	}
	f.h.WaitSlot(t, workspace, "agents.sidebar", listed)

	f.h.Event(t, workspace, "agents.sidebar", "newWith/list", "newWith", "agent:codex")

	var rows []record
	testutil.Eventually(t, func() bool {
		rows = nil
		return f.run(t, workspace, "agents.sessions", map[string]any{}, &rows) == nil && len(rows) == 1 && rows[0].Agent == "codex"
	}, restartWait)
}
