package files

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReplaceSetsTheModeAndLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hook")
	require.NoError(t, os.WriteFile(path, []byte("old"), 0o600))

	require.NoError(t, Replace(path, []byte("new"), 0o755))

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o755), info.Mode().Perm())
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "new", string(data))

	busy := filepath.Join(dir, "busy")
	require.NoError(t, os.MkdirAll(filepath.Join(busy, "in"), 0o700))
	require.Error(t, Replace(busy, []byte("x"), 0o600))
	left, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, left, 2)
}

func TestOnlySaveCreatesTheFolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", "b")

	require.Error(t, Replace(path, []byte("x"), 0o600))
	require.NoError(t, Save(path, []byte("x")))

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "x", string(data))
}
