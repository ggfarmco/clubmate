package cli_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/session"
	"clubmate/internal/testutil"
	"clubmate/internal/workspace"
)

func coreCLI(t *testing.T) func(args ...string) (string, int) {
	t.Helper()
	bins := t.TempDir()
	for _, name := range []string{"clubmate", "clubmate-core", "clubmate-session"} {
		data, err := os.ReadFile(testutil.BuildBinary(t, "clubmate/cmd/"+name))
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(bins, name), data, 0o755))
	}
	dirs := testutil.ShortDirs(t)
	env := append(os.Environ(), "CLUBMATE_STATE_DIR="+dirs.State, "CLUBMATE_RUNTIME_DIR="+dirs.Runtime, "CLUBMATE_HOME_WORKSPACE_DIR="+filepath.Join(t.TempDir(), "home"))
	clubmate := func(args ...string) (string, int) {
		cmd := exec.Command(filepath.Join(bins, "clubmate"), args...)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return string(out), exit.ExitCode()
		}
		require.NoError(t, err, string(out))
		return string(out), 0
	}
	t.Cleanup(func() {
		out, code := clubmate("core", "status")
		var pid int
		if code == 0 {
			_, _ = fmt.Sscanf(out, "running pid=%d", &pid)
			_ = syscall.Kill(pid, syscall.SIGTERM)
		}
	})
	return clubmate
}

func TestSessionSurvivesCoreStop(t *testing.T) {
	clubmate := coreCLI(t)
	_, code := clubmate("core", "start")
	require.Equal(t, 0, code)
	var p workspace.Workspace
	out, _ := clubmate("workspace", "create", "demo", "--json")
	require.NoError(t, json.Unmarshal([]byte(out), &p))
	out, _ = clubmate("session", "create", "--workspace", p.ID, "--", "sh", "-c", "exec cat")
	sid := strings.TrimSpace(out)
	var before []session.Session
	out, _ = clubmate("session", "list", "--json")
	require.NoError(t, json.Unmarshal([]byte(out), &before))
	require.Len(t, before, 1)
	require.Equal(t, sid, before[0].ID)
	s := before[0]
	t.Cleanup(func() {
		_ = syscall.Kill(-s.PGID, syscall.SIGKILL)
		_ = syscall.Kill(s.HostPID, syscall.SIGKILL)
	})

	_, code = clubmate("core", "stop")
	require.Equal(t, 0, code)
	assert.True(t, testutil.Alive(s.HostPID))
	assert.True(t, testutil.Alive(s.ChildPID))

	_, code = clubmate("core", "start")
	require.Equal(t, 0, code)
	var list []session.Session
	out, _ = clubmate("session", "list", "--json")
	require.NoError(t, json.Unmarshal([]byte(out), &list))
	require.Len(t, list, 1)
	assert.Equal(t, session.StateRunning, list[0].State)
}
