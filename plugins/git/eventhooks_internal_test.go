package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOldTrustStillValid(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, hooksDir), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, setupScript), []byte("true\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, hooksDir, "worktree-include"), []byte(".env\n"), 0o600))
	k := hooks{primary: dir}

	key, _, err := k.trustKey(dir, setupScript, []byte("true\n"))

	require.NoError(t, err)
	assert.Equal(t, trustPrefix+k.repoHash()+"/ad6ca44ef53c159ae0f018a5be807664f9fdc516713566760e1ca2d6dde0a18a", key)
}
