package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/plugins/agents/harness"
)

// TestADirectCodexSessionGoesOnAfterARestart holds that Codex runs through its App Server with no setting.
func TestADirectCodexSessionGoesOnAfterARestart(t *testing.T) {
	t.Parallel()
	fake := testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakecodex")
	f := startEnv(t, []string{"CLUBMATE_AGENTS_COMMAND_CODEX=" + fake, "FAKECODEX_DIR=" + t.TempDir()}, map[string]any{})
	ws := f.workspace(t, newRepo(t))
	var out startReply
	require.NoError(t, f.run(t, ws, "agents.new", map[string]any{"agent": "codex", "prompt": "PLAY tools"}, &out))
	first := f.waitStatus(t, ws, out.Session, "done")
	f.restartPlugin(t, ws)
	f.prompt(t, ws, out.Session, "REQUEST")
	f.waitRecord(t, ws, out.Session, "a second turn", func(r record) bool { return r.Turns == 2 && r.Status == "done" })
	assert.Equal(t, first.AgentSessionID, f.session(t, ws, out.Session).AgentSessionID)
	text, err := json.Marshal(f.transcript(t, ws, out.Session))
	require.NoError(t, err)
	assert.Contains(t, string(text), "done")
	assert.Contains(t, string(text), "method not found: future/request", "Codex gets a refusal for a request that Clubmate does not know")
}

// TestAUserWithOnlyCodex goes the way of a user who has no Claude: the route, the models, the wait for a sign-in, a question, a permission and the limits.
func TestAUserWithOnlyCodex(t *testing.T) {
	t.Parallel()
	fake := testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakecodex")
	threads := t.TempDir()
	f := startEnv(t, []string{"CLUBMATE_AGENTS_COMMAND_CODEX=" + fake, "FAKECODEX_DIR=" + threads, "FAKECODEX_LOGIN=yes", "CLAUDE_CONFIG_DIR=" + t.TempDir()}, map[string]any{})
	ws := f.workspace(t, newRepo(t))
	other := f.newSession(t, ws)
	route := map[string]any{"route": "direct"}
	require.Error(t, f.runAs(t, ws, other, "agents.codex-route", route, nil), "only the user picks the route")
	require.NoError(t, f.run(t, ws, "agents.codex-route", route, nil))
	var models struct {
		Agents []struct{ Models, Efforts, Modes []struct{ Value string } }
	}
	testutil.Eventually(t, func() bool {
		return f.run(t, ws, "agents.models", map[string]any{"agent": "codex"}, &models) == nil && len(models.Agents[0].Models) == 2 && len(models.Agents[0].Modes) == 4
	}, wait)

	var out startReply
	require.NoError(t, f.runAs(t, ws, other, "agents.new", map[string]any{"agent": "codex", "kind": "fix", "size": "S"}, &out))
	f.waitAgentState(t, ws, "codex", "sign in")
	write(t, filepath.Join(threads, "signed-in"), "")
	f.prompt(t, ws, out.Session, "ASK")
	asked := f.waitStatus(t, ws, out.Session, "waiting")
	require.NoError(t, f.runAs(t, ws, other, "agents.elicitation", map[string]any{"session": out.Session, "request": asked.Pending[0], "action": "accept", "answers": []map[string]string{{"key": "color", "value": "Blue"}}}, nil))
	f.waitStatus(t, ws, out.Session, "done")

	f.prompt(t, ws, out.Session, "TOOL")
	asked = f.waitStatus(t, ws, out.Session, "waiting")
	f.pickPermission(t, ws, out.Session, asked.Pending[0], "decline")
	f.waitRecord(t, ws, out.Session, "the end of the turn", func(r record) bool { return r.Status == "done" && r.Turns == 2 })

	var usage struct {
		Quotas []struct {
			Provider, Name string
			Windows        []struct{ Minutes, Used int }
		}
	}
	testutil.Eventually(t, func() bool {
		return f.run(t, ws, "agents.usage", map[string]any{}, &usage) == nil && len(usage.Quotas) == 2
	}, wait)
	for _, q := range usage.Quotas {
		assert.NotEmpty(t, q.Windows, q.Name)
	}
}

// TestALandedCodexKeepsItsFolderUntilTheTurnEnds holds the calls after a landing: Codex starts the hook of Clubmate in the folder, so with no folder it refuses each call.
func TestALandedCodexKeepsItsFolderUntilTheTurnEnds(t *testing.T) {
	t.Parallel()
	fake := testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakecodex")
	f := startEnv(t, []string{"CLUBMATE_AGENTS_COMMAND_CODEX=" + fake, "FAKECODEX_DIR=" + t.TempDir()}, map[string]any{}, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
	repo := newRepo(t)
	ws := f.workspace(t, repo)
	kid := f.newChild(t, ws, f.newLander(t, ws), map[string]any{"agent": "codex", "branch": "c1", "prompt": "go"})
	f.waitStatus(t, ws, kid.Session, "done")
	f.prompt(t, ws, kid.Session, "TOOL")
	asked := f.waitStatus(t, ws, kid.Session, "waiting")
	write(t, filepath.Join(kid.Worktree, "c.go"), "c\n")
	git(t, kid.Worktree, "add", ".")
	git(t, kid.Worktree, "commit", "-qm", "c")

	require.NoError(t, f.runAs(t, ws, kid.Session, "git.land", map[string]any{"path": kid.Worktree, "message": "feat: c"}, nil))
	assert.FileExists(t, filepath.Join(repo, "c.go"))
	assert.DirExists(t, kid.Worktree)
	f.pickPermission(t, ws, kid.Session, asked.Pending[0], "decline")
	testutil.Eventually(t, func() bool {
		_, err := os.Stat(kid.Worktree)
		return os.IsNotExist(err) && git(t, repo, "branch", "--list", "c1") == ""
	}, wait)
}

// TestACodexSessionInPlanModeOpensWithItAndLeavesIt holds a session that planned before a restart: a mode that nobody sees would let Codex change no file.
func TestACodexSessionInPlanModeOpensWithItAndLeavesIt(t *testing.T) {
	t.Parallel()
	fake := testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakecodex")
	f := startEnv(t, []string{"CLUBMATE_AGENTS_COMMAND_CODEX=" + fake, "FAKECODEX_DIR=" + t.TempDir()}, map[string]any{})
	ws := f.workspace(t, newRepo(t))
	var out startReply
	require.NoError(t, f.run(t, ws, "agents.new", map[string]any{"agent": "codex", "prompt": "PLAY tools"}, &out))
	f.waitStatus(t, ws, out.Session, "done")
	picks := func(value string) {
		require.NoError(t, f.run(t, ws, "agents.config", map[string]any{"session": out.Session, "id": "collaboration_mode", "value": value}, nil))
	}
	mode := func() string {
		var got struct{ ConfigOptions []harness.ConfigOption }
		require.NoError(t, f.run(t, ws, "agents.transcript", map[string]any{"session": out.Session}, &got))
		for _, o := range got.ConfigOptions {
			if o.ID == "collaboration_mode" {
				return o.Current()
			}
		}
		return ""
	}
	picks("plan")
	f.restartPlugin(t, ws)
	f.prompt(t, ws, out.Session, "PLAY planMode")
	f.waitRecord(t, ws, out.Session, "the plan", func(r record) bool { return r.Turns == 2 && r.Status == "done" })
	assert.Equal(t, "plan", mode())
	picks("default")
	assert.Equal(t, "default", mode())
}
