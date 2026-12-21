package main_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/internal/testutil/storecontract"
	"clubmate/plugins/internal/gitrepo"
)

func TestOnlyTheUserStartsASessionInAnotherWorktree(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{}, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
	workspace, _, second := f.twoFolders(t)
	git(t, second, "branch", "old")

	assert.ErrorContains(t, f.runAs(t, workspace, "", "agents.new", map[string]any{"worktree": second}, nil), "only the user may set worktree")
	assert.ErrorContains(t, f.run(t, workspace, "agents.new", map[string]any{"worktree": second, "repo": second, "slug": "x"}, nil), "worktree and repo don't go together")

	var there, branched child
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"worktree": second}, &there))
	assert.Equal(t, second, f.session(t, workspace, there.Session).Worktree)
	var tidy child
	require.NoError(t, f.h.PluginCallResult(t, "memory", "command.run", map[string]any{"id": "agents.new", "workspaceId": workspace, "args": map[string]any{"worktree": second, "kind": "review", "size": "S", "background": true}}, &tidy))
	assert.Equal(t, second, f.session(t, workspace, tidy.Session).Worktree)
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"worktree": second, "branch": "old"}, &branched))
	assert.Equal(t, filepath.Join(second, ".worktrees", "old"), branched.Worktree)
	testutil.Eventually(t, func() bool { return gitrepo.BranchAt(context.Background(), branched.Worktree) == "old" }, restartWait)
}

func TestPhoneWordIsHome(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	parent, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	repo := repoIn(t, parent, "shop")
	feat := addWorktree(t, repo, "feat")
	git(t, repo, "branch", "old")
	workspace := f.workspace(t, repo)
	_, err = f.h.Svc.SetWorktree(t.Context(), workspace, repo, feat)
	require.NoError(t, err)

	var out json.RawMessage
	require.NoError(t, f.run(t, workspace, "agents.places", map[string]any{}, &out))

	got := normalize(t, strings.NewReplacer(parent, filepath.Dir(fixtureWorktree)), out)
	storecontract.Check(t, "./plugins/agents -run PhoneWordIsHome", "agents-places.json", got)
}

func TestCmdNStartsInSelectedSessionsWorktree(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{})
	repo := newRepo(t)
	feat := addWorktree(t, repo, "feat")
	workspace := f.workspace(t, repo)
	_, err := f.h.Svc.SetWorktree(t.Context(), workspace, repo, feat)
	require.NoError(t, err)

	home := f.newSession(t, workspace)
	assert.Equal(t, repo, f.session(t, workspace, home).Worktree)

	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"worktree": feat}, nil))
	assert.Equal(t, feat, f.session(t, workspace, f.newSession(t, workspace)).Worktree)
	git(t, feat, "commit", "-q", "--allow-empty", "-m", "feat")
	var branched child
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"branch": "next"}, &branched))
	testutil.Eventually(t, func() bool { return gitrepo.BranchAt(context.Background(), branched.Worktree) == "next" }, restartWait)
	assert.Equal(t, git(t, repo, "rev-parse", "main"), git(t, repo, "rev-parse", "next"))
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"worktree": feat}, nil))

	var unknown child
	require.NoError(t, f.runAs(t, workspace, "", "agents.new", map[string]any{"kind": "fix", "size": "S"}, &unknown))
	assert.Equal(t, repo, unknown.Worktree)

	f.pick(t, workspace, home)
	before := f.sessionsWhere(t, workspace, 6, func(record) bool { return true })
	f.fire(t, workspace, "agents.sidebar", "new", "new", nil)
	after := f.sessionsWhere(t, workspace, 7, func(record) bool { return true })
	for _, rec := range after {
		if !slices.ContainsFunc(before, func(old record) bool { return old.ID == rec.ID }) {
			assert.Equal(t, repo, rec.Worktree)
		}
	}

	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"worktree": feat}, nil))
	require.NoError(t, os.RemoveAll(feat))
	assert.Equal(t, repo, f.session(t, workspace, f.newSession(t, workspace)).Worktree)
}
