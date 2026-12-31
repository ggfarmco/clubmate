package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

func TestScopeSymlinkOut(t *testing.T) {
	root := realDir(t)
	repo, outside := filepath.Join(root, "repo"), filepath.Join(root, "outside")
	gitRepo(t, repo, "")
	write(t, filepath.Join(outside, "config.md"), "# secret")
	require.NoError(t, os.Symlink(outside, filepath.Join(repo, "docs")))

	_, _, err := load(filepath.Join(repo, "docs", "config.md"), testScope(t, repo))

	assert.EqualError(t, err, "not in workspace")
}

func TestAGuestReadsTheStoredCopiesOnlyOfTheBoardsTheySee(t *testing.T) {
	root := realDir(t)
	repo, kept := filepath.Join(root, "repo"), filepath.Join(root, "dossier", "ws")
	gitRepo(t, repo, "")
	open, hidden := filepath.Join(kept, "fc_open", "plan.md"), filepath.Join(kept, "fc_hidden", "plan.md")
	write(t, open, "# Open")
	write(t, hidden, "# Hidden")
	ws := contract.Workspace{ID: "ws", Folders: []contract.Folder{{Path: repo}}}
	reads := func(person, path string, sees ...string) error {
		ctx := pluginsdk.WithSubject(t.Context(), pluginsdk.Subject{Person: person, Kind: contract.KindApp})
		_, _, err := load(path, allowed(ctx, ws, nil, kept, func(card string) error {
			if !slices.Contains(sees, card) {
				return errors.New("no right")
			}
			return nil
		}))
		return err
	}
	require.NoError(t, reads("prs_guest", open, "fc_open"))
	require.ErrorIs(t, reads("prs_guest", hidden, "fc_open"), errNotInWorkspace)
	require.ErrorIs(t, reads("prs_guest", open), errNotInWorkspace, "the board was taken away")
	require.NoError(t, reads(contract.PersonOwner, hidden))
}

func testScope(t *testing.T, repo string) func(string) bool {
	t.Helper()
	return workspaceScope(t.Context(), contract.Workspace{ID: "ws", Folders: []contract.Folder{{Path: repo}}}, nil)
}

func realDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	return dir
}

func gitRepo(t *testing.T, repo, linked string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(repo, 0o700))
	steps := [][]string{
		{"init", "-q", "-b", "main"},
		{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init"},
	}
	if linked != "" {
		steps = append(steps, []string{"worktree", "add", "-q", "-b", "feat", linked})
	}
	for _, args := range steps {
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}
