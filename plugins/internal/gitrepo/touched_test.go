package gitrepo_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/gitrepo"
)

func TestTouchedFiles(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	for _, name := range []string{"edited.go", "gone.go", "same.go", ".gitignore"} {
		write(t, filepath.Join(repo, name), "x\n")
	}
	write(t, filepath.Join(repo, ".gitignore"), "*.log\n")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "init")
	git(t, repo, "switch", "-qc", "feat")
	write(t, filepath.Join(repo, "committed.go"), "c\n")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "feat")
	write(t, filepath.Join(repo, "edited.go"), "y\n")
	git(t, repo, "rm", "-q", "gone.go")
	write(t, filepath.Join(repo, "new.go"), "n\n")
	write(t, filepath.Join(repo, "debug.log"), "l\n")

	got, err := gitrepo.TouchedFiles(t.Context(), repo, "main")

	require.NoError(t, err)
	assert.Equal(t, []string{"committed.go", "edited.go", "gone.go", "new.go"}, got.Files)
	assert.Equal(t, []string{"new.go"}, got.Untracked)
	assert.NotEmpty(t, got.MergeBase)
}

func TestIndexStampChangesWhenAWorktreeStages(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	write(t, filepath.Join(repo, "a.go"), "a\n")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "init")
	tree := filepath.Join(repo, ".worktrees", "feat")
	git(t, repo, "worktree", "add", "-q", "-b", "feat", tree)
	main, feat := gitrepo.IndexStamp(repo), gitrepo.IndexStamp(tree)
	require.NotEmpty(t, main)
	require.NotEmpty(t, feat)

	write(t, filepath.Join(tree, "new.go"), "n\n")
	git(t, tree, "add", ".")

	assert.Equal(t, main, gitrepo.IndexStamp(repo))
	assert.NotEqual(t, feat, gitrepo.IndexStamp(tree))
}

func TestRepoRootNeverReachesTheHomeFolder(t *testing.T) {
	raw := t.TempDir()
	t.Setenv("HOME", raw)
	home, err := filepath.EvalSymlinks(raw)
	require.NoError(t, err)
	inner := filepath.Join(home, "develop", "repo")
	for _, dir := range []string{home, inner} {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".git"), 0o700))
	}

	_, fromBelow := gitrepo.RepoRoot(filepath.Join(home, "develop", "notes"))
	_, atHome := gitrepo.RepoRoot(home)
	got, ok := gitrepo.RepoRoot(filepath.Join(inner, "sub"))

	assert.False(t, fromBelow)
	assert.False(t, atHome)
	assert.True(t, ok)
	assert.Equal(t, inner, got)
}
