package testutil

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/paths"
)

func TestPruneBinCacheDropsEntriesOfRemovedRoots(t *testing.T) {
	dir := t.TempDir()
	liveRoot := t.TempDir()
	gone := filepath.Join(dir, "gone")
	live := filepath.Join(dir, "live")
	empty := filepath.Join(dir, "empty")
	for entry, root := range map[string]string{gone: filepath.Join(liveRoot, "removed"), live: liveRoot, empty: ""} {
		require.NoError(t, os.Mkdir(entry, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(entry, binRootMarker), []byte(root), 0o600))
	}

	pruneBinCache(dir, time.Now().Add(-binCacheTTL))

	assert.NoDirExists(t, gone)
	assert.DirExists(t, live)
	assert.DirExists(t, empty)
}

func TestATestDirOthersCanWriteIsRefused(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "cq")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(dir) })
	require.NoError(t, os.Chmod(dir, 0o777))
	t.Setenv(TestDirEnv, dir)

	_, err = binCacheDir()

	assert.ErrorIs(t, err, paths.ErrInsecureRuntimeDir)
}
