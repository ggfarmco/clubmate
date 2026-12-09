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
	"clubmate/pkg/contract"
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

	var paths, words []string
	for _, w := range out.Worktrees {
		paths, words = append(paths, w.Path), append(words, w.Word)
	}
	assert.Equal(t, []string{first, zeta, alpha, second}, paths)
	assert.Equal(t, []string{"home", "", "", "home"}, words)
	assert.Equal(t, "0", out.Worktrees[0].Group)
	assert.NotEmpty(t, out.Worktrees[1].Group)
	assert.Empty(t, out.Worktrees[2].Group)
	assert.Equal(t, []placeBranch{{Repo: first, Name: "old", Word: "+ worktree"}}, out.Branches)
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

func TestCmdNStartsInAWorkspaceFolderThatIsNoRepoRoot(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	plain, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	workspace := f.workspace(t, plain)
	repo := repoIn(t, plain, "shop")
	sub := filepath.Join(newRepo(t), "ads")
	require.NoError(t, os.Mkdir(sub, 0o700))
	for _, folder := range []string{repo, sub} {
		_, err := f.h.Svc.AddRepo(t.Context(), workspace, folder, contract.FolderMeta{})
		require.NoError(t, err)
	}

	for _, folder := range []string{plain, sub} {
		var out child
		require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"worktree": folder}, &out))
		assert.Equal(t, folder, out.Worktree)
	}
	assert.ErrorContains(t, f.run(t, workspace, "agents.new", map[string]any{"worktree": plain, "branch": "next"}, nil), "not in a git folder")
	assert.ErrorContains(t, f.run(t, workspace, "agents.new", map[string]any{"worktree": newRepo(t)}, nil), "not in a git folder")
}

func TestGroupOrderHomeFirst(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	repo := newRepo(t)
	feat := addWorktree(t, repo, "feat")
	workspace := f.workspace(t, repo)
	var there child
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"worktree": feat}, &there))
	var home child
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"worktree": repo}, &home))
	_, err := f.h.Svc.SetWorktree(t.Context(), workspace, repo, feat)
	require.NoError(t, err)

	var rows []struct{ ID, ListGroupKey string }
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &rows))
	keys := map[string]string{}
	for _, row := range rows {
		keys[row.ID] = row.ListGroupKey
	}
	assert.Equal(t, "0", keys[home.Session])
	assert.Greater(t, keys[there.Session], keys[home.Session])
	f.pick(t, workspace, there.Session)
	assert.Equal(t, "1", f.sidebarItem(t, workspace, "wt:"+repo).Detail)
}
