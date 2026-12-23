package main_test

import (
	"fmt"
	"path/filepath"
	"testing"
)

func branchTree(t *testing.T, repo, name string, commits int, pushed bool) string {
	t.Helper()
	dir := filepath.Join(repo, ".worktrees", name)
	git(t, repo, "worktree", "add", "-q", "-b", name, dir)
	for i := range commits {
		write(t, filepath.Join(dir, fmt.Sprintf("%s-%d.go", name, i)), "one\n")
		git(t, dir, "add", ".")
		git(t, dir, "commit", "-qm", name)
	}
	if pushed {
		git(t, dir, "push", "-q", "-u", "origin", name)
	}
	return dir
}
