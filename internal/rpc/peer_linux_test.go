package rpc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/core"
	"clubmate/internal/paths"
	"clubmate/internal/proc"
	"clubmate/internal/session"
	"clubmate/internal/workspace"
	"clubmate/pkg/contract"
)

func TestRemoteBaseLinuxPeer(t *testing.T) {
	require.Zero(t, PeerPID(nil))
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	require.Zero(t, PeerPID(a))
	require.Equal(t, core.PeerUnknown, new(core.Service).ClassifyPeer(PeerPID(a)).Kind)
	require.Equal(t, core.PeerUnknown, new(core.Service).ClassifyPeer(1).Kind)
}

func TestLinuxPeerHelper(t *testing.T) {
	addr := os.Getenv("CM_TEST_SOCKET")
	if addr == "" {
		t.Skip("helper")
	}
	c, err := net.Dial("unix", addr)
	require.NoError(t, err)
	defer c.Close()
	var request [1]byte
	for {
		if _, err := io.ReadFull(c, request[:]); err != nil {
			return
		}
		answer := byte('X')
		client, err := Dial(t.Context(), os.Getenv("CM_TEST_CORE"))
		if err == nil {
			if client.Call(t.Context(), "core.ping", empty{}, nil) == nil {
				answer = 'O'
				if errors.Is(client.Call(t.Context(), "workspace.create", map[string]string{"name": "forbidden"}, nil), ErrDenied) {
					answer = 'A'
				}
			}
			client.Close()
		}
		if _, err := c.Write([]byte{answer}); err != nil {
			return
		}
	}
}

func TestLinuxDelegatedPeers(t *testing.T) { delegatedPeers(t, false) }
func TestLinuxCachedOrphan(t *testing.T)   { delegatedPeers(t, true) }

func delegatedPeers(t *testing.T, cached bool) {
	dir, err := proc.AgentDirectory()
	require.NoError(t, err)
	if err = os.MkdirAll(dir, 0700); err != nil {
		if os.Getenv("CM_TEST_DELEGATED") != "" {
			t.Fatal(err)
		}
		t.Skipf("needs a delegated cgroup v2 unit: %v", err)
	}
	db, err := workspace.Open(filepath.Join(t.TempDir(), "workspaces.db"))
	require.NoError(t, err)
	defer db.Close()
	dirs := paths.Dirs{State: t.TempDir(), Runtime: t.TempDir()}
	require.NoError(t, os.Chmod(dirs.Runtime, 0700))
	require.NoError(t, dirs.Ensure())
	var opts []core.Option
	if cached {
		opts = []core.Option{core.WithSnapshotTTL(1500 * time.Millisecond), core.WithProcessList(proc.List)}
	}
	service := func() *core.Service {
		return core.NewService(db, session.NewManager(dirs, ""), proc.NewTracker(proc.ReadEnv), proc.Snapshot, opts...)
	}
	svc := service()
	ws, err := svc.CreateWorkspace(t.Context(), "test", nil)
	require.NoError(t, err)
	owner := core.RootOwner{Plugin: "agents", PID: os.Getpid()}
	ln, err := net.Listen("unix", dirs.CoreSocket())
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	server := NewServer(svc, nil)
	go func() { done <- server.Serve(ctx, ln) }()
	defer func() { cancel(); require.NoError(t, <-done) }()
	if cli := os.Getenv("CM_TEST_CLI"); cli != "" {
		cmd := exec.Command(cli, "core", "status")
		cmd.Env = append(os.Environ(), "CLUBMATE_RUNTIME_DIR="+dirs.Runtime, "CLUBMATE_STATE_DIR="+dirs.State)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
		require.Contains(t, string(out), fmt.Sprintf("running pid=%d", os.Getpid()))
	}
	controls := map[int]net.Conn{}
	check := func(pid int, want byte) {
		t.Helper()
		c := controls[pid]
		require.NoError(t, c.SetDeadline(time.Now().Add(5*time.Second)))
		_, err := c.Write([]byte{1})
		require.NoError(t, err)
		var got [1]byte
		_, err = io.ReadFull(c, got[:])
		require.NoError(t, err)
		require.Equal(t, want, got[0])
	}
	sock := filepath.Join(t.TempDir(), "peer")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	require.NoError(t, err)
	defer listener.Close()
	accept := func() int {
		t.Helper()
		require.NoError(t, listener.SetDeadline(time.Now().Add(10*time.Second)))
		c, err := listener.AcceptUnix()
		require.NoError(t, err)
		t.Cleanup(func() { _ = c.Close() })
		require.NoError(t, paths.VerifyPeer(c))
		pid := PeerPID(c)
		require.Positive(t, pid)
		controls[pid] = c
		return pid
	}
	bin, err := os.Executable()
	require.NoError(t, err)
	env := append(os.Environ(), "CM_TEST_SOCKET="+sock, "CM_TEST_CORE="+dirs.CoreSocket())
	if cached {
		leaf, err := os.MkdirTemp(dir, "launch-")
		require.NoError(t, err)
		t.Cleanup(func() { _ = os.Remove(leaf) })
		root := exec.Command("sh", "-ec", `echo $$ > "$1/cgroup.procs"; echo ready; read a; setsid "$2" -test.run=^TestLinuxPeerHelper$ </dev/null >/dev/null 2>&1 & exit 0`, "test", leaf, bin)
		root.Env = env
		in, err := root.StdinPipe()
		require.NoError(t, err)
		defer in.Close()
		out, err := root.StdoutPipe()
		require.NoError(t, err)
		require.NoError(t, root.Start())
		t.Cleanup(func() { _ = root.Process.Kill(); _ = root.Wait() })
		_, err = io.ReadFull(out, make([]byte, 6))
		require.NoError(t, err)
		rec, err := svc.RegisterProcess(t.Context(), owner, contract.RegisterProcessParams{WorkspaceID: ws.ID, PID: root.Process.Pid, Agent: true, Label: "root"})
		require.NoError(t, err)
		sample := func() []proc.Node {
			t.Helper()
			nodes, err := svc.ProcessTree(t.Context(), core.TreeFilter{WorkspaceID: ws.ID})
			require.NoError(t, err)
			return nodes
		}
		require.Len(t, sample(), 1)
		warm := time.Now()
		_, err = io.WriteString(in, "go\n")
		require.NoError(t, err)
		require.NoError(t, root.Wait())
		svc.UnregisterProcess(owner, rec.PID)
		peer := accept()
		time.Sleep(time.Second - time.Since(warm))
		require.Empty(t, sample(), "cached snapshot predates fork")
		require.Len(t, svc.ProcessRoots(ws.ID), 1)
		check(peer, 'X')
		time.Sleep(1600*time.Millisecond - time.Since(warm))
		nodes := sample()
		require.Len(t, nodes, 1)
		require.Equal(t, rec.ID, nodes[0].SessionID)
		require.Equal(t, peer, nodes[0].Process.PID)
		require.True(t, nodes[0].Orphan)
		check(peer, 'X')
		killed, err := svc.KillProcesses(t.Context(), core.KillRequest{WorkspaceID: ws.ID, OrphansOnly: true})
		require.NoError(t, err)
		require.Equal(t, []int{peer}, killed)
		require.Eventually(t, func() bool {
			_, err := svc.ProcessTree(t.Context(), core.TreeFilter{})
			return err == nil && len(svc.ProcessRoots(ws.ID)) == 0
		}, 5*time.Second, 100*time.Millisecond)
		return
	}
	launch := func(scoped bool) (*exec.Cmd, int) {
		t.Helper()

		cmd := exec.Command(bin, "-test.run=^TestLinuxPeerHelper$")
		if scoped {
			leaf, err := os.MkdirTemp(dir, "launch-")
			require.NoError(t, err)
			t.Cleanup(func() { _ = os.Remove(leaf) })
			// Move the trusted launcher before fork. Its child execs and connects.
			cmd = exec.Command("sh", "-ec", `echo $$ > "$1/cgroup.procs"; "$2" -test.run=^TestLinuxPeerHelper$ & wait`, "test", leaf, bin)
		}
		cmd.Env = env
		cmd.Stderr = os.Stderr
		require.NoError(t, cmd.Start())
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		return cmd, accept()
	}
	root, peer := launch(true)
	sibling, other := launch(true)
	cli, outside := launch(false)
	require.Equal(t, cli.Process.Pid, outside)
	require.Equal(t, core.PeerOutside, svc.ClassifyPeer(outside).Kind)
	require.Equal(t, core.PeerUnknown, svc.ClassifyPeer(peer).Kind)
	check(peer, 'X')
	params := contract.RegisterProcessParams{WorkspaceID: ws.ID, PID: root.Process.Pid, Agent: true, Label: "scoped"}
	_, err = svc.RegisterProcess(t.Context(), core.RootOwner{PID: sibling.Process.Pid}, params)
	require.ErrorIs(t, err, core.ErrNotOwned)
	require.Equal(t, core.PeerUnknown, svc.ClassifyPeer(peer).Kind)
	check(peer, 'X')
	stale := core.NewService(db, nil, nil, func() ([]proc.Process, error) {
		list, err := proc.List()
		for i := range list {
			list[i].StartTime = list[i].StartTime.Add(-time.Second)
		}
		return list, err
	})
	_, err = stale.RegisterProcess(t.Context(), owner, params)
	require.ErrorIs(t, err, core.ErrNotOwned)
	rec, err := svc.RegisterProcess(t.Context(), owner, params)
	require.NoError(t, err)
	require.NoError(t, svc.SetRootSessions(owner, params.PID, []string{"agt_mine"}))
	tree := func(want ...int) {
		t.Helper()
		nodes, err := svc.ProcessTree(t.Context(), core.TreeFilter{SessionID: rec.ID})
		require.NoError(t, err)
		var got []int
		for _, n := range nodes {
			got = append(got, n.Process.PID)
		}
		require.ElementsMatch(t, want, got)
	}
	tree(params.PID, peer)
	check(peer, 'A')
	check(other, 'X')
	bound := svc.ClassifyPeer(peer)
	require.Equal(t, core.Peer{Kind: core.PeerAgent, Roots: []string{rec.ID}}, bound)
	require.True(t, svc.RootsHost(bound.Roots, "agt_mine"))
	require.False(t, svc.RootsHost(bound.Roots, "agt_other"))
	require.Equal(t, core.PeerUnknown, svc.ClassifyPeer(other).Kind)
	require.Equal(t, core.PeerUnknown, service().ClassifyPeer(peer).Kind)
	require.NoError(t, root.Process.Kill())
	_ = root.Wait()
	parent, err := proc.ParentPID(peer)
	require.NoError(t, err)
	require.NotEqual(t, params.PID, parent)
	tree(peer)
	require.Equal(t, core.PeerUnknown, svc.ClassifyPeer(peer).Kind)
	check(peer, 'X')
	require.False(t, svc.RootsHost(bound.Roots, "agt_mine"))
	require.Equal(t, core.PeerOutside, svc.ClassifyPeer(outside).Kind)
	params.PID = outside
	_, err = svc.RegisterProcess(t.Context(), owner, params)
	require.ErrorIs(t, err, core.ErrNotOwned)
}

// A transport without Unix credentials must stop before principal or s.open.
func TestLinuxUnresolvedPeerBeforePrincipal(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	called := make(chan struct{}, 1)
	s := NewServer(new(core.Service), nil, WithAppLookup(func(int) bool { called <- struct{}{}; return true }))
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, ln) }()
	c, err := net.Dial("tcp", ln.Addr().String())
	require.NoError(t, err)
	defer c.Close()
	require.NoError(t, c.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, err = c.Read(make([]byte, 1))
	require.ErrorIs(t, err, io.EOF)
	cancel()
	require.NoError(t, <-done)
	require.Empty(t, called)
	require.Zero(t, s.clientSeq)
}
