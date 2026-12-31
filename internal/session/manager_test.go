package session_test

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"clubmate/internal/session"
	"clubmate/internal/testutil"
)

func spawn(t *testing.T, m *session.Manager, command ...string) session.Session {
	t.Helper()
	s, err := m.Create(t.Context(), session.CreateRequest{WorkspaceID: "prj_x", Command: command})
	require.NoError(t, err)
	t.Cleanup(func() { stop(t, s) })
	return s
}

func stop(t *testing.T, s session.Session) {
	t.Helper()
	_ = unix.Kill(-s.PGID, unix.SIGKILL)
	_ = unix.Kill(s.HostPID, unix.SIGKILL)
	testutil.Eventually(t, func() bool { return errors.Is(unix.Kill(s.HostPID, 0), unix.ESRCH) }, 3*time.Second)
}

func TestManagerSessionsSurviveManagerRestart(t *testing.T) {
	dirs := testutil.ShortDirs(t)
	bin := os.Getenv("CM_TEST_SESSION_BINARY")
	if bin == "" {
		bin = testutil.BuildBinary(t, "clubmate/cmd/clubmate-session")
	}
	s := spawn(t, session.NewManager(dirs, bin), "sh", "-c", "exec cat")
	list, err := session.NewManager(dirs, bin).List(t.Context(), session.ListFilter{WorkspaceID: "prj_x"})
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, s.ID, list[0].ID)
	assert.Equal(t, session.StateRunning, list[0].State)
}

func TestTerminalsKeepTheEditorOfTheRemovedNeovimPlugin(t *testing.T) {
	m := session.NewManager(testutil.ShortDirs(t), testutil.BuildBinary(t, "clubmate/cmd/clubmate-session"))
	s, err := m.Create(t.Context(), session.CreateRequest{WorkspaceID: "prj_x", Owner: "editor-nvim", Command: []string{"cat"}})
	require.NoError(t, err)
	t.Cleanup(func() { stop(t, s) })
	list, err := m.List(t.Context(), session.ListFilter{Owner: "terminals"})
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, s.ID, list[0].ID)
	assert.Equal(t, "editor-nvim", list[0].FormerOwner)
}
