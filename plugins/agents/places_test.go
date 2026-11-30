package main_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/plugins/internal/gitrepo"
)

type placesOut struct {
	Repos []struct {
		Label      string `json:"label"`
		PhoneLabel string `json:"phoneLabel"`
		Reason     string `json:"reason"`
		Use        string `json:"use"`
	} `json:"repos"`
	Worktrees []struct {
		Path      string `json:"path"`
		Word      string `json:"word"`
		PhoneWord string `json:"phoneWord"`
		Group     string `json:"listGroupKey"`
	} `json:"worktrees"`
	Branches []placeBranch `json:"branches"`
}

type placeBranch struct {
	Repo string `json:"repo"`
	Name string `json:"name"`
	Word string `json:"word"`
}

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
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"worktree": second, "branch": "old"}, &branched))
	assert.Equal(t, filepath.Join(second, ".worktrees", "old"), branched.Worktree)
	testutil.Eventually(t, func() bool { return gitrepo.BranchAt(context.Background(), branched.Worktree) == "old" }, restartWait)
}

func TestPlacesListsWorktreesInSidebarOrderBranchesAndGateRefusal(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	workspace, first, second := f.twoFolders(t)
	zeta, alpha := addWorktree(t, first, "zeta"), addWorktree(t, first, "alpha")
	git(t, first, "branch", "old")
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"worktree": zeta}, nil))
	f.addContainsGate(t, workspace, second, "Bash", "rm")

	var out placesOut
	require.NoError(t, f.run(t, workspace, "agents.places", map[string]any{"agent": "codex"}, &out))

	require.Len(t, out.Repos, 2)
	firstName, secondName := filepath.Base(first), filepath.Base(second)
	assert.Equal(t, "Worktrees · "+firstName, out.Repos[0].Label)
	assert.Equal(t, "In · "+firstName, out.Repos[0].PhoneLabel)
	assert.Empty(t, out.Repos[0].Reason)
	assert.Equal(t, "Worktrees · "+secondName+" · Tool call gates", out.Repos[1].Label)
	assert.Equal(t, "Codex can't run here: "+secondName+" has Tool call gates", out.Repos[1].Reason)
	assert.Equal(t, "claude", out.Repos[1].Use)

	var paths, words, phoneWords []string
	for _, w := range out.Worktrees {
		paths, words, phoneWords = append(paths, w.Path), append(words, w.Word), append(phoneWords, w.PhoneWord)
	}
	assert.Equal(t, []string{first, zeta, alpha, second}, paths)
	assert.Equal(t, []string{"current", "", "", "current"}, words)
	assert.Equal(t, "current on the Mac", phoneWords[0])
	assert.Equal(t, "0", out.Worktrees[0].Group)
	assert.NotEmpty(t, out.Worktrees[1].Group)
	assert.Empty(t, out.Worktrees[2].Group)
	assert.Equal(t, []placeBranch{{Repo: first, Name: "old", Word: "+ worktree"}}, out.Branches)
}
