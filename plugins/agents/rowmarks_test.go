package main

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCleanUpFromALinkedWorktreeOwnsItsFolder(t *testing.T) {
	t.Parallel()
	repo, other := t.TempDir(), t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "i"}} {
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	linked := filepath.Join(t.TempDir(), "feat")
	out, err := exec.Command("git", "-C", repo, "worktree", "add", "-q", "-b", "feat", linked).CombinedOutput()
	require.NoError(t, err, string(out))

	assert.Equal(t, repo, owningFolder(t.Context(), []string{other, repo}, linked))
	assert.Empty(t, owningFolder(t.Context(), []string{other}, linked))
}
