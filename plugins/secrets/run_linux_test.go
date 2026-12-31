package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/core"
	"clubmate/internal/proc"
	"clubmate/internal/workspace"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

type brokerHost struct {
	*fakeHost
	service *core.Service
	owner   core.RootOwner
	refuse  bool
	scope   string
}

func (h *brokerHost) RegisterAgentProcess(ctx context.Context, ws string, pid int, label string) (pluginsdk.ProcessRoot, error) {
	h.scope, _, _ = proc.AgentScope(pid)
	return h.service.RegisterProcess(ctx, h.owner, contract.RegisterProcessParams{WorkspaceID: ws, PID: pid, Label: label, Agent: true})
}

func (h *brokerHost) SetAgentProcessSessions(_ context.Context, pid int, sessions []string) error {
	if h.refuse {
		return core.ErrNotOwned
	}
	return h.service.SetRootSessions(h.owner, pid, sessions)
}

func TestLinuxSecretRunRegistration(t *testing.T) {
	if os.Getenv("TEST_DELEGATED") != "1" {
		t.Skip("requires delegated cgroup v2")
	}
	dir := t.TempDir()
	store, err := workspace.Open(filepath.Join(dir, "ws.db"))
	require.NoError(t, err)
	defer store.Close()
	svc := core.NewService(store, nil, proc.NewTracker(proc.ReadEnv, os.Getpid()), proc.Snapshot)
	ws, err := svc.CreateWorkspace(t.Context(), "run", nil)
	require.NoError(t, err)
	h := &brokerHost{fakeHost: newFakeHost(), service: svc, owner: core.RootOwner{Plugin: "secrets", PID: os.Getpid()}}
	p := newPlugin(newMemValues(), dir)
	p.startOwn(t.Context())
	defer p.stop()
	p.h = h
	previous := ""
	for _, refuse := range []bool{true, false} {
		h.refuse = refuse
		cmd := exec.Command("/bin/sh", "-c", `test "$(cat <&3 | wc -c)" -eq 1 && echo ready > released && sleep 10`)
		cmd.Dir = dir
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		err = p.startAsAgent(t.Context(), cmd, "session", ws.ID, "test")
		require.NotEmpty(t, h.scope)
		require.NotEqual(t, previous, h.scope)
		previous = h.scope
		if refuse {
			require.ErrorIs(t, err, errNoStart)
			require.NoFileExists(t, filepath.Join(dir, "released"))
			continue
		}
		require.NoError(t, err)
		defer func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); _ = cmd.Wait() }()
		peer := svc.ClassifyPeer(cmd.Process.Pid)
		require.Equal(t, core.PeerAgent, peer.Kind)
		require.True(t, svc.RootsHost(peer.Roots, "session"))
		require.False(t, svc.RootsHost(peer.Roots, "other"))
		require.Eventually(t, func() bool { _, err := os.Stat(filepath.Join(dir, "released")); return err == nil }, 5*time.Second, 10*time.Millisecond)
	}
}
