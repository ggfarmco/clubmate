package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClaudeProjectDir(t *testing.T) {
	tests := []struct {
		path string
		want string
	}{
		{"/Users/a/my.repo_x", "-Users-a-my-repo-x"},
		{"/Users/me/.config/nvim", "-Users-me--config-nvim"},
		{
			"/private/var/folders/s0/ct9rsqss6dn7wgxm3_15s4ph0000gn/T/bashrule.1iaW",
			"-private-var-folders-s0-ct9rsqss6dn7wgxm3-15s4ph0000gn-T-bashrule-1iaW",
		},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			assert.Equal(t, tt.want, claudeProjectDir(tt.path))
		})
	}
}

func TestReverseRestores(t *testing.T) {
	real, patch, dirs := memoryEdit(t, map[string]string{"MEMORY.md": "a"}, func(dir string) {
		write(t, filepath.Join(dir, "MEMORY.md"), "A")
	})
	require.NoError(t, reverseMemory(t.Context(), patch, dirs))
	assert.Equal(t, "a", read(t, real, "MEMORY.md"))
}

func TestReverseUndoesAddsDeletesAndBinaryEdits(t *testing.T) {
	real, patch, dirs := memoryEdit(t, map[string]string{"bin.md": "a\x00b", "old.md": "b"}, func(dir string) {
		write(t, filepath.Join(dir, "bin.md"), "c\x00d")
		require.NoError(t, os.Remove(filepath.Join(dir, "old.md")))
		write(t, filepath.Join(dir, "new.md"), "n")
	})
	require.NoError(t, reverseMemory(t.Context(), patch, dirs))
	assert.Equal(t, "a\x00b", read(t, real, "bin.md"))
	assert.Equal(t, "b", read(t, real, "old.md"))
	assert.NoFileExists(t, filepath.Join(real, "new.md"))
}

func TestReverseChangesNothingWhenThePatchNoLongerFits(t *testing.T) {
	real, patch, dirs := memoryEdit(t, map[string]string{"MEMORY.md": "a", "n.md": "b"}, func(dir string) {
		write(t, filepath.Join(dir, "MEMORY.md"), "A")
		write(t, filepath.Join(dir, "n.md"), "B")
	})
	write(t, filepath.Join(real, "MEMORY.md"), "changed by a day session")
	assert.Error(t, reverseMemory(t.Context(), patch, dirs))
	assert.Equal(t, "changed by a day session", read(t, real, "MEMORY.md"))
	assert.Equal(t, "B", read(t, real, "n.md"))
}

func memoryEdit(t *testing.T, before map[string]string, change func(dir string)) (string, []byte, map[string]string) {
	t.Helper()
	real := t.TempDir()
	for name, content := range before {
		write(t, filepath.Join(real, name), content)
	}
	repo := filepath.Join(t.TempDir(), "repo")
	require.NoError(t, initMemoryRepo(t.Context(), repo))
	slot := filepath.Join(repo, memoryRoot, "0")
	snapshot := func(message string) {
		require.NoError(t, os.RemoveAll(slot))
		require.NoError(t, copyMemory(real, slot))
		_, err := sandboxGit(t.Context(), repo, "add", "-A")
		require.NoError(t, err)
		_, err = sandboxGit(t.Context(), repo, "commit", "-qm", message)
		require.NoError(t, err)
	}
	snapshot("before")
	change(real)
	snapshot("after")
	patch, err := sandboxGit(t.Context(), repo, "diff", "--binary", "--no-color", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/", "HEAD~1", "HEAD", "--", memoryRoot+"/")
	require.NoError(t, err)
	return real, patch, map[string]string{"0": real}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	require.NoError(t, err)
	return string(data)
}
