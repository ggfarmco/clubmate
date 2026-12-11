package main_test

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func baseTree(t *testing.T) (string, string) {
	t.Helper()
	repo := newRepo(t)
	b := filepath.Join(repo, ".worktrees", "B")
	git(t, repo, "worktree", "add", "-q", "-b", "A", filepath.Join(repo, ".worktrees", "A"))
	git(t, repo, "worktree", "add", "-q", "-b", "B", b, "A")
	git(t, repo, "config", "branch.B.clubmate-base", "A")
	return repo, b
}

func (f *fixture) recordBase(t *testing.T, repo, branch string, base any) {
	t.Helper()
	real, err := filepath.EvalSymlinks(repo)
	require.NoError(t, err)
	value, err := json.Marshal(base)
	require.NoError(t, err)
	require.NoError(t, f.h.KV.Set(t.Context(), "git", "worktree-base/"+real+"/"+branch, value))
}
