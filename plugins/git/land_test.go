package main_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type landed struct {
	Commit  string `json:"commit"`
	Into    string `json:"into"`
	Removed bool   `json:"removed"`
	Note    string `json:"note"`
}

func featWorktree(t *testing.T) (string, string) {
	t.Helper()
	repo := committedRepo(t)
	write(t, filepath.Join(repo, "s.go"), "one\n")
	git(t, repo, "add", "s.go")
	git(t, repo, "commit", "-qm", "s")
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	feat := filepath.Join(dir, "feat")
	git(t, repo, "worktree", "add", "-q", "-b", "feat", feat)
	write(t, filepath.Join(feat, "b.go"), "two\n")
	write(t, filepath.Join(feat, "s.go"), "two\n")
	git(t, feat, "add", ".")
	git(t, feat, "commit", "-qm", "two")
	return repo, feat
}

func preCommit(t *testing.T, repo, script string) {
	t.Helper()
	hooks := filepath.Join(repo, ".git", "hooks")
	require.NoError(t, os.MkdirAll(hooks, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte("#!/bin/sh\n"+script+"\n"), 0o755))
}

func TestLandKeepsASourceBranchThatMovedMeanwhile(t *testing.T) {
	t.Parallel()
	repo, feat := featWorktree(t)
	preCommit(t, repo, "unset GIT_DIR GIT_INDEX_FILE GIT_WORK_TREE\ngit -C '"+feat+"' commit -q --no-verify --allow-empty -m later")
	h, id := open(t, repo)

	var res landed
	require.NoError(t, runCommand(t, h, id, "git.land", map[string]string{"path": feat, "message": "feat: b"}, &res))

	assert.Equal(t, res.Commit, git(t, repo, "rev-parse", "main"))
	assert.False(t, res.Removed)
	assert.Contains(t, res.Note, "feat moved")
	assert.DirExists(t, feat)
	assert.Equal(t, "later", git(t, repo, "log", "-1", "--format=%s", "feat"))
}
