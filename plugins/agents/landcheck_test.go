package main_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func landCheckSetup(t *testing.T, childPrompt string) (*fixture, string, string, child) {
	t.Helper()
	never := filepath.Join(t.TempDir(), "never")
	f := start(t, map[string]any{"prompt": []map[string]any{{"match": "hold", "wait": never}}}, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	parent := f.newLander(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{"branch": "c1", "prompt": childPrompt})
	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return strings.Contains(promptText(t, c), childPrompt) })
	write(t, filepath.Join(kid.Worktree, "c.go"), "c\n")
	git(t, kid.Worktree, "add", ".")
	git(t, kid.Worktree, "commit", "-qm", "c")
	return f, workspace, parent, kid
}

func TestAgentCannotLandAnotherSessionsWorktree(t *testing.T) {
	t.Parallel()
	f, workspace, _, kid := landCheckSetup(t, "go")
	f.waitStatus(t, workspace, kid.Session, "done")
	other := f.newSession(t, workspace)

	for _, caller := range []string{other, ""} {
		err := f.runAs(t, workspace, caller, "git.land", map[string]any{"path": kid.Worktree, "message": "feat: c"}, nil)
		require.ErrorContains(t, err, "git_land lands only your own worktree or the worktree of one of your child sessions", caller)
	}
	assert.DirExists(t, kid.Worktree)
	assert.Equal(t, "done", f.session(t, workspace, kid.Session).Status)
}

func TestLandKeepsTheWorktreeOfAChildWhoseTurnRuns(t *testing.T) {
	t.Parallel()
	f, workspace, parent, kid := landCheckSetup(t, "hold")

	var res struct {
		Commit  string `json:"commit"`
		Removed bool   `json:"removed"`
		Note    string `json:"note"`
	}
	require.NoError(t, f.runAs(t, workspace, parent, "git.land", map[string]any{"path": kid.Worktree, "message": "feat: c"}, &res))

	assert.NotEmpty(t, res.Commit)
	assert.False(t, res.Removed)
	assert.Contains(t, res.Note, "an agent turn still runs in it")
	assert.DirExists(t, kid.Worktree)
	assert.Equal(t, "running", f.session(t, workspace, kid.Session).Status)
}
