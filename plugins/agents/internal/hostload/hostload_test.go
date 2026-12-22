package hostload

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestHungSimctlIsKilledWithItsChildAndOneRefreshRuns(t *testing.T) {
	dir := t.TempDir()
	starts := filepath.Join(dir, "starts")
	script := "#!/bin/sh\necho x >> " + starts + "\nsleep 300 &\nexec sleep 300\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "xcrun"), []byte(script), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	old := simsTimeout
	simsTimeout = time.Second
	t.Cleanup(func() { simsTimeout = old })

	m := &Machine{}
	done := make(chan struct{})
	go func() {
		m.RefreshSims(time.Now(), 0)
		close(done)
	}()
	testutil.Eventually(t, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.refreshing
	}, 5*time.Second)
	m.RefreshSims(time.Now(), 0)
	testutil.Eventually(t, func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	}, 10*time.Second)

	raw, err := os.ReadFile(starts)
	require.NoError(t, err)
	assert.Equal(t, "x\n", string(raw))
	assert.Nil(t, m.BootedSims())
}
