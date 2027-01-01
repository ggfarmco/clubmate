package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/core"
	"clubmate/internal/proc"
	"clubmate/internal/workspace"
	"clubmate/pkg/contract"
	"clubmate/plugins/agents/agent/acpconn"
)

// Run directly at the launch boundary. No app, plugin connection or
// registerProc goroutine exists, including on the second launch.
func TestRemoteBaseLinuxLaunch(t *testing.T) {
	dir := t.TempDir()
	root, err := proc.AgentDirectory()
	require.NoError(t, err)
	previous := ""
	for _, mode := range []string{"fresh", "resume"} {
		p, err := startProc(launch{connect: acpconn.New, argv: []string{"/bin/sh", "-c", `cat /proc/$$/cgroup > "$1"; /bin/sh -c 'cat /proc/$$/cgroup' >> "$1"`, "agent", mode}}, "test", dir, nil, nil, nil)
		path := filepath.Join(dir, mode)
		if os.Getenv("TEST_DELEGATED") != "1" && err != nil {
			require.Nil(t, p)
			require.NoFileExists(t, path)
			return
		}
		require.NoError(t, err)
		select {
		case <-p.gone:
		case <-time.After(5 * time.Second):
			t.Fatal("agent hung")
		}
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		lines := strings.Fields(string(raw))
		require.Len(t, lines, 2)
		require.Equal(t, lines[0], lines[1])
		require.True(t, strings.HasPrefix(lines[0], "0::"+strings.TrimPrefix(root, "/sys/fs/cgroup")+"/launch-"), lines)
		require.NotEqual(t, previous, lines[0])
		previous = lines[0]
		t.Log(lines)
	}
}

func TestLinuxPeerDuringRegistration(t *testing.T) {
	if os.Getenv("TEST_DELEGATED") != "1" {
		t.Skip("requires delegated cgroup v2")
	}
	dir := t.TempDir()
	store, err := workspace.Open(filepath.Join(dir, "ws.db"))
	require.NoError(t, err)
	defer store.Close()
	svc := core.NewService(store, nil, proc.NewTracker(proc.ReadEnv, os.Getpid()), proc.Snapshot)
	ws, err := svc.CreateWorkspace(t.Context(), "test", nil)
	require.NoError(t, err)
	p, err := startProc(launch{connect: acpconn.New, argv: []string{"/bin/sh", "-c", "sleep 60 & echo $! > child; wait"}}, "test", dir, nil, nil, nil)
	require.NoError(t, err)
	defer p.shutdown()
	var child int
	require.Eventually(t, func() bool {
		data, _ := os.ReadFile(filepath.Join(dir, "child"))
		child, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		return child > 1
	}, 5*time.Second, 10*time.Millisecond)
	verify := func(kind core.PeerKind) {
		for _, pid := range []int{p.pgid, child} {
			require.Equal(t, kind, svc.ClassifyPeer(pid).Kind)
		}
		require.Equal(t, core.PeerOutside, svc.ClassifyPeer(os.Getpid()).Kind)
	}
	verify(core.PeerUnknown)
	owner := core.RootOwner{Plugin: "agents", PID: os.Getpid()}
	args := contract.RegisterProcessParams{WorkspaceID: ws.ID, PID: p.pgid, Agent: true}
	_, err = svc.RegisterProcess(t.Context(), owner, args)
	require.Error(t, err)
	verify(core.PeerUnknown)
	args.Label = "test"
	_, err = svc.RegisterProcess(t.Context(), owner, args)
	require.NoError(t, err)
	verify(core.PeerAgent)
}
