package proc

import (
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestLinuxProcess(t *testing.T) {
	pid := os.Getpid()
	start, err := StartTime(pid)
	require.NoError(t, err)
	require.True(t, matches(Target{pid, start}))
	require.NoError(t, signalTarget(Target{pid, start}, 0))
	require.ErrorIs(t, signalTarget(Target{pid, start.Add(time.Second)}, 0), syscall.ESRCH)
	require.False(t, matches(Target{pid, start.Add(time.Second)}))
	parent, err := ParentPID(pid)
	require.NoError(t, err)
	require.Equal(t, os.Getppid(), parent)
	list, err := Snapshot()
	require.NoError(t, err)
	var found bool
	for _, p := range list {
		if p.PID == pid {
			require.Equal(t, start, p.StartTime)
			found = true
		}
	}
	require.True(t, found)
	_, err = ReadEnv(pid)
	require.NoError(t, err)
	require.Equal(t, os.Args, ReadArgs(pid))
	_, ok := Executable(pid)
	require.True(t, ok)
	_, ok = Cwd(pid)
	require.True(t, ok)
	cpu, err := HostCPUTicks()
	require.NoError(t, err)
	require.Positive(t, cpu.Total)
	mem, err := HostMemFree()
	require.NoError(t, err)
	require.Positive(t, mem)
	_, _, err = AgentScope(-1)
	require.Error(t, err)
}

func TestScopeBoundaries(t *testing.T) {
	for _, raw := range []string{"", "0::relative", "0::/../x", "0::/x\n0::/y", "0::/foo (deleted)"} {
		_, err := unified(raw)
		require.Error(t, err)
	}
	for _, outside := range []string{"/other/agents/a", "/unit/agents2/a", "/unit", "/unit/agent"} {
		scope, err := launchScope("/unit/agents", outside)
		require.NoError(t, err)
		require.Empty(t, scope)
	}
	_, err := launchScope("/unit/agents", "/unit/agents")
	require.Error(t, err)
	scope, err := launchScope("/unit/agents", "/unit/agents/a/sub")
	require.NoError(t, err)
	require.Equal(t, "/unit/agents/a", scope)
}

func TestScopeEmptyRequiresEvidence(t *testing.T) {
	dir := t.TempDir()
	require.False(t, ScopeEmpty(dir))
	for _, data := range []string{"", "frozen 0\n", "populated 1\nfrozen 0\n", "populated unknown\n", "populated 00\n", "frozen 0\npopulated 0\n"} {
		require.NoError(t, os.WriteFile(dir+"/cgroup.events", []byte(data), 0600))
		require.Equal(t, data == "frozen 0\npopulated 0\n", ScopeEmpty(dir), data)
	}
	require.True(t, ScopeEmpty(dir+"/removed"))
}
