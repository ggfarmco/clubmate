package gitrepo_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/gitrepo"
)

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
