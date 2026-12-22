package memoryfiles

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReverseChangesNothingWhenThePatchNoLongerFits(t *testing.T) {
	real, patch, dirs := memoryEdit(t, map[string]string{"MEMORY.md": "a", "n.md": "b"}, func(dir string) {
		write(t, filepath.Join(dir, "MEMORY.md"), "A")
		write(t, filepath.Join(dir, "n.md"), "B")
	})
	write(t, filepath.Join(real, "MEMORY.md"), "changed by a day session")
	assert.Error(t, Reverse(t.Context(), patch, dirs))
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
		_, err := Git(t.Context(), repo, "add", "-A")
		require.NoError(t, err)
		_, err = Git(t.Context(), repo, "commit", "-qm", message)
		require.NoError(t, err)
	}
	snapshot("before")
	change(real)
	snapshot("after")
	patch, err := Git(t.Context(), repo, "diff", "--binary", "--no-color", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/", "HEAD~1", "HEAD", "--", memoryRoot+"/")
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
