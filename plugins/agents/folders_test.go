package main_test

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

type folderSession struct {
	Session  string `json:"session"`
	Title    string `json:"title"`
	Status   string `json:"status"`
	Worktree string `json:"worktree"`
}

func addWorktree(t *testing.T, repo, branch string) string {
	t.Helper()
	path := filepath.Join(repo, ".worktrees", branch)
	out, err := exec.Command("git", "-C", repo, "worktree", "add", "-q", "-b", branch, path).CombinedOutput()
	require.NoError(t, err, string(out))
	return path
}

func sheetNodes(n sdui.Node, kind string) []sdui.Node {
	var out []sdui.Node
	if n.Type == kind {
		out = append(out, n)
	}
	for _, child := range n.Children {
		out = append(out, sheetNodes(child, kind)...)
	}
	return out
}
