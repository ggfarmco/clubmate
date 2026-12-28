package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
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

func TestGrantOpensOnlyItsFile(t *testing.T) {
	root := realDir(t)
	board := filepath.Join(root, "factory", sharedDir, "ws", "board")
	plan, note, outside := filepath.Join(board, "plan.md"), filepath.Join(board, "note.md"), filepath.Join(root, "outside.md")
	for _, path := range []string{plan, note, outside} {
		write(t, path, "# x")
	}
	require.NoError(t, os.Symlink(outside, filepath.Join(board, "leak.md")))
	d := &docs{factory: filepath.Join(root, "factory"), key: []byte("key")}
	grant := d.grant("ws", plan, "Team")

	v := docView{from: "Team"}
	render([]byte("[Note](note.md#part) [Outside](leak.md)"), plan, within(board), nil, nil, d.linkGrants(&v, "ws"))
	require.Equal(t, map[string]string{note: d.grant("ws", note, "Team")}, v.grants)
	_, _, ok := d.granted("other", note, v.grants[note])
	require.False(t, ok)
	name, _, ok := d.granted("ws", plan, grant)
	assert.True(t, ok)
	assert.Equal(t, "Team", name)
	for path, forged := range map[string]string{note: grant, outside: d.grant("ws", outside, "Team"), filepath.Join(board, "leak.md"): d.grant("ws", filepath.Join(board, "leak.md"), "Team"), plan: (&docs{factory: d.factory}).grant("ws", plan, "Team")} {
		_, _, ok := d.granted("ws", path, forged)
		assert.False(t, ok, path)
	}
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
