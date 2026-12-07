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

func TestPruneBinCacheDropsOnlyStaleEntries(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, "stale")
	fresh := filepath.Join(dir, "fresh")
	require.NoError(t, os.Mkdir(stale, 0o700))
	require.NoError(t, os.Mkdir(fresh, 0o700))
	old := time.Now().Add(-binCacheTTL - time.Hour)
	require.NoError(t, os.Chtimes(stale, old, old))

	pruneBinCache(dir, time.Now().Add(-binCacheTTL))

	assert.NoDirExists(t, stale)
	assert.DirExists(t, fresh)
}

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

func TestShortDirsAndBinariesGoToTheTestDir(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "cq")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv(TestDirEnv, dir)

	d := ShortDirs(t)
	cache, err := binCacheDir()

	require.NoError(t, err)
	assert.Equal(t, dir, filepath.Dir(d.Runtime))
	assert.Equal(t, filepath.Join(dir, "bin"), cache)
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
