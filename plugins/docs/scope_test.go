package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/docext"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/wikiroot"
)

func TestScope(t *testing.T) {
	root := realDir(t)
	repo, linked, uploads := filepath.Join(root, "repo"), filepath.Join(root, "linked"), filepath.Join(root, "uploads")
	gitRepo(t, repo, linked)
	write(t, filepath.Join(repo, "a.md"), "# A")
	write(t, filepath.Join(linked, "b.md"), "# B")
	write(t, filepath.Join(uploads, "agt_a", "x", "c.md"), "# C")
	write(t, filepath.Join(uploads, "agt_b", "x", "d.md"), "# D")
	write(t, filepath.Join(repo, ".env"), "SECRET=1")
	write(t, filepath.Join(repo, "big.md"), string(make([]byte, docext.MaxBytes+1)))
	require.NoError(t, syscall.Mkfifo(filepath.Join(repo, "pipe.md"), 0o600))
	allow := testScope(t, repo, filepath.Join(uploads, "agt_a"))

	tests := []struct {
		name string
		path string
		err  string
	}{
		{"folder", filepath.Join(repo, "a.md"), ""},
		{"linked worktree", filepath.Join(linked, "b.md"), ""},
		{"uploads", filepath.Join(uploads, "agt_a", "x", "c.md"), ""},
		{"another session's upload", filepath.Join(uploads, "agt_b", "x", "d.md"), "not in workspace"},
		{"outside", "/etc/x.md", "not in workspace"},
		{"not a document", filepath.Join(repo, ".env"), "not a document"},
		{"too large", filepath.Join(repo, "big.md"), "too large"},
		{"fifo", filepath.Join(repo, "pipe.md"), "not a document"},
		{"missing", filepath.Join(repo, "gone.md"), "not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := load(tt.path, allow)
			if tt.err == "" {
				assert.NoError(t, err)
				return
			}
			assert.EqualError(t, err, tt.err)
		})
	}
}

func TestScopeSymlinkOut(t *testing.T) {
	root := realDir(t)
	repo, outside := filepath.Join(root, "repo"), filepath.Join(root, "outside")
	gitRepo(t, repo, "")
	write(t, filepath.Join(outside, "config.md"), "# secret")
	require.NoError(t, os.Symlink(outside, filepath.Join(repo, "docs")))

	_, _, err := load(filepath.Join(repo, "docs", "config.md"), testScope(t, repo))

	assert.EqualError(t, err, "not in workspace")
}

func testScope(t *testing.T, repo string, uploads ...string) func(string) bool {
	t.Helper()
	trees, err := gitrepo.Worktrees(t.Context(), repo)
	require.NoError(t, err)
	ws := contract.Workspace{ID: "ws", Folders: []contract.Folder{{Path: repo}}}
	return allowed(ws, map[string][]gitrepo.Worktree{repo: trees}, uploads)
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

func TestScopeIncludesWorkspaceWiki(t *testing.T) {
	t.Setenv("CLUBMATE_WIKI_DIR", realDir(t))
	root := realDir(t)
	repo, other := filepath.Join(root, "repo"), filepath.Join(root, "other")
	gitRepo(t, repo, "")
	gitRepo(t, other, "")
	mine, err := wikiroot.Ensure(t.Context(), repo)
	require.NoError(t, err)
	theirs, err := wikiroot.Ensure(t.Context(), other)
	require.NoError(t, err)
	write(t, filepath.Join(mine.Dir, "a.md"), "# A")
	write(t, filepath.Join(theirs.Dir, "b.md"), "# B")

	allow := workspaceScope(t.Context(), contract.Workspace{ID: "ws", Folders: []contract.Folder{{Path: repo}}}, nil)

	assert.True(t, allow(filepath.Join(mine.Dir, "a.md")))
	assert.False(t, allow(filepath.Join(theirs.Dir, "b.md")))
}
