package fifoenv

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLinuxParent(t *testing.T) {
	parent, name, err := parentOf(os.Getpid())
	require.NoError(t, err)
	require.Equal(t, os.Getppid(), parent)
	require.NotEmpty(t, name)
	_, _, err = parentOf(-1)
	require.Error(t, err)
}

func TestReaderInSeparateThreadTable(t *testing.T) {
	tasks := t.TempDir()
	for _, tid := range []string{"11", "12"} {
		require.NoError(t, os.MkdirAll(filepath.Join(tasks, tid, "fd"), 0700))
	}
	fifo := filepath.Join(t.TempDir(), "pipe")
	id, err := Make(fifo)
	require.NoError(t, err)
	require.NoError(t, os.Symlink(fifo, filepath.Join(tasks, "12", "fd", "3")))
	found, err := hasFIFO(tasks, id)
	require.NoError(t, err)
	require.True(t, found)
}

func TestUnreadableReaderEvidence(t *testing.T) {
	if _, err := readers(0, 0); !os.IsPermission(err) {
		t.Skip("no inaccessible same-user descriptor table")
	}
	p := startProgram(t)
	stop := p.serve("secret", readers, func(int) { t.Error("unexpected write") })
	require.Empty(t, p.read())
	require.NoError(t, stop())
	require.EqualValues(t, 1, p.blind.Load())
}
