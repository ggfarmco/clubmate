package fswatch

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestRemoteBaseLinuxPlatform(t *testing.T) {
	stop, err := Watch(nil, nil, 0, func([]string, bool) { t.Fatal("unexpected callback") })
	require.Error(t, err)
	require.Nil(t, stop)
}

func TestLinuxMovingTrees(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(other, "tree", "deep"), 0700))
	events := make(chan string, 64)
	stop, err := Watch([]string{root}, nil, 10, func(paths []string, overflow bool) {
		if overflow {
			events <- "overflow"
		}
		for _, p := range paths {
			events <- p
		}
	})
	require.NoError(t, err)
	defer stop()
	want := func(name string) {
		t.Helper()
		select {
		case got := <-events:
			require.Equal(t, name, got)
		case <-time.After(5 * time.Second):
			t.Fatal("missing", name)
		}
	}
	src, dst := filepath.Join(other, "tree"), filepath.Join(root, "tree")
	require.NoError(t, os.Rename(src, dst))
	want("overflow")
	file := filepath.Join(dst, "deep", "file")
	require.NoError(t, os.WriteFile(file, nil, 0600))
	want(file)
	require.NoError(t, os.Rename(dst, src))
	want("overflow")
	require.NoError(t, os.WriteFile(filepath.Join(src, "deep", "gone"), nil, 0600))
	live := filepath.Join(root, "live")
	require.NoError(t, os.WriteFile(live, nil, 0600))
	want(live)
}

func TestLinuxWatchLoss(t *testing.T) {
	require.Equal(t, 30*time.Second, pollInterval)
	buf := make([]byte, unix.SizeofInotifyEvent)
	binary.NativeEndian.PutUint32(buf[4:], unix.IN_Q_OVERFLOW)
	p := newPending(Keep, 1)
	require.True(t, (&tree{dirs: map[int]string{0: "/"}}).consume(buf, p))
	p.record("a")
	p.record("b")
	require.True(t, p.overflow)
	events := make(chan bool, 8)
	stop := watch(nil, p, func(_ []string, b bool) {
		select {
		case events <- b:
		default:
		}
	}, func([]string) (*tree, error) { return nil, unix.ENOSPC }, 20*time.Millisecond)
	defer stop()
	for range 2 {
		select {
		case b := <-events:
			require.True(t, b)
		case <-time.After(time.Second):
			t.Fatal("missing poll")
		}
	}
}
