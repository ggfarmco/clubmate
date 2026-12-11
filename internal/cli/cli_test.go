package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/buildinfo"
	"clubmate/internal/bus"
	"clubmate/internal/cli"
	"clubmate/internal/paths"
	"clubmate/internal/plugin"
	"clubmate/internal/rpc"
	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/session"
	"clubmate/internal/sessionhost"
	"clubmate/internal/testutil"
	"clubmate/internal/wire"
	"clubmate/internal/workspace"
)

func startCore(t *testing.T) *bus.Bus {
	t.Helper()
	dirs := testutil.ShortDirs(t)
	srv, b := testutil.NewRPCServerIn(t, dirs)
	serveIn(t, srv, dirs)
	return b
}

func serve(t *testing.T, srv *rpc.Server) {
	t.Helper()
	serveIn(t, srv, testutil.ShortDirs(t))
}

func serveIn(t *testing.T, srv *rpc.Server, dirs paths.Dirs) {
	t.Helper()
	t.Setenv("CLUBMATE_STATE_DIR", dirs.State)
	t.Setenv("CLUBMATE_RUNTIME_DIR", dirs.Runtime)
	l, err := net.Listen("unix", dirs.CoreSocket())
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, l) }()
	t.Cleanup(func() {
		cancel()
		assert.NoError(t, <-done)
	})
}

func run(t *testing.T, args ...string) []byte {
	t.Helper()
	var stdout, stderr bytes.Buffer
	root := cli.NewRoot(&stdout, &stderr)
	root.SetArgs(args)
	require.NoError(t, root.Execute(), stderr.String())
	return stdout.Bytes()
}

func TestVersionCommandJSON(t *testing.T) {
	prevVersion, prevCommit := buildinfo.Version, buildinfo.Commit
	buildinfo.Version, buildinfo.Commit = "1.2.3", "abcdef0123"
	t.Cleanup(func() { buildinfo.Version, buildinfo.Commit = prevVersion, prevCommit })
	var got struct {
		Version         string `json:"version"`
		Commit          string `json:"commit"`
		SessionProtocol int    `json:"sessionProtocol"`
	}
	require.NoError(t, json.Unmarshal(run(t, "version", "--json"), &got))
	assert.Equal(t, "1.2.3", got.Version)
	assert.Equal(t, "abcdef0123", got.Commit)
	assert.Equal(t, sessionhost.Protocol, got.SessionProtocol)
}

func TestAttachReconnectsWhileSessionLives(t *testing.T) {
	sid, ln := fakeSessionHost(t)
	go func() {
		first, err := ln.Accept()
		if err != nil {
			return
		}
		wire.WriteFrame(first, wire.Frame{Type: wire.FrameData, Payload: []byte("one ")})
		first.Close()
		second, err := ln.Accept()
		if err != nil {
			return
		}
		wire.WriteFrame(second, wire.Frame{Type: wire.FrameData, Payload: []byte("two")})
		wire.WriteFrame(second, wire.Frame{Type: wire.FrameExit, Payload: wire.ExitPayload(0)})
		second.Close()
	}()
	assert.Equal(t, "one two", string(run(t, "attach", sid)))
}

func TestAttachSkipsTheReplayItAlreadyShowed(t *testing.T) {
	sid, ln := fakeSessionHost(t)
	offset := func(t wire.FrameType, off uint64) wire.Frame {
		return wire.Frame{Type: t, Payload: wire.OffsetPayload(off)}
	}
	data := func(s string) wire.Frame { return wire.Frame{Type: wire.FrameData, Payload: []byte(s)} }
	go func() {
		for _, frames := range [][]wire.Frame{
			{offset(wire.FrameReplay, 0), data("one "), offset(wire.FrameMark, 4), data("tw")},
			{offset(wire.FrameReplay, 2), data("e two"), data(" three"), offset(wire.FrameMark, 13), {Type: wire.FrameExit, Payload: wire.ExitPayload(0)}},
		} {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			for _, f := range frames {
				wire.WriteFrame(conn, f)
			}
			conn.Close()
		}
	}()
	assert.Equal(t, "one two three", string(run(t, "attach", sid)))
}

func TestAttachGivesUpWhenSessionIsGone(t *testing.T) {
	sid, ln := fakeSessionHost(t)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		ln.Close()
		conn.Close()
	}()
	var stdout, stderr bytes.Buffer
	root := cli.NewRoot(&stdout, &stderr)
	root.SetArgs([]string{"attach", sid})
	assert.ErrorContains(t, root.Execute(), "connection lost")
}

func TestAttachExitsOnSIGHUPWhileInputIsStuck(t *testing.T) {
	sid, ln := fakeSessionHost(t)
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := ln.Accept()
		if err == nil {
			accepted <- conn
		}
	}()
	cmd := exec.Command(testutil.BuildBinary(t, "clubmate/cmd/clubmate"), "attach", sid)
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	conn := <-accepted
	t.Cleanup(func() { conn.Close() })
	go stdin.Write(bytes.Repeat([]byte("x"), 1<<20))
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(testutil.Timeout(5*time.Second))))
	_, err = io.ReadFull(conn, make([]byte, 64<<10))
	require.NoError(t, err)
	require.NoError(t, cmd.Process.Signal(syscall.SIGHUP))
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(testutil.Timeout(3 * time.Second)):
		assert.Fail(t, "attach hung after SIGHUP")
	}
}

func fakeSessionHost(t *testing.T) (string, net.Listener) {
	t.Helper()
	dirs := testutil.ShortDirs(t)
	t.Setenv("CLUBMATE_STATE_DIR", dirs.State)
	t.Setenv("CLUBMATE_RUNTIME_DIR", dirs.Runtime)
	sid := session.IDPrefix + "_0123456789abcdef"
	ln, err := net.Listen("unix", dirs.SessionSocket(sid))
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })
	return sid, ln
}

func TestBusReadFollowStreamsNewEvents(t *testing.T) {
	startCore(t)
	run(t, "bus", "publish", "demo.old")
	var stdout syncBuffer
	root := cli.NewRoot(&stdout, &stdout)
	root.SetArgs([]string{"bus", "read", "demo.*", "--follow"})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- root.ExecuteContext(ctx) }()
	testutil.Eventually(t, func() bool { return strings.Contains(stdout.String(), "demo.old") }, 3*time.Second)
	run(t, "bus", "publish", "demo.new", `{"n":2}`)
	testutil.Eventually(t, func() bool { return strings.Contains(stdout.String(), `demo.new`) }, 3*time.Second)
	cancel()
	require.NoError(t, <-done)
	assert.Equal(t, 2, strings.Count(stdout.String(), " cli "))
}

func TestBusReadFollowPagesBacklogBeyondLimit(t *testing.T) {
	b := startCore(t)
	for range 300 {
		_, err := b.Publish(t.Context(), "demo.x", "test", nil)
		require.NoError(t, err)
	}
	stdout := syncBuffer{delay: time.Millisecond}
	root := cli.NewRoot(&stdout, &stdout)
	root.SetArgs([]string{"bus", "read", "demo.*", "--limit", "100", "--follow", "--json"})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- root.ExecuteContext(ctx) }()
	testutil.Eventually(t, func() bool { return strings.Count(stdout.String(), "\n") >= 300 }, 3*time.Second)
	testutil.Never(t, func() bool { return strings.Count(stdout.String(), "\n") > 300 }, 100*time.Millisecond)
	cancel()
	require.NoError(t, <-done)
	var seqs []int64
	for line := range strings.Lines(stdout.String()) {
		var e bus.Event
		require.NoError(t, json.Unmarshal([]byte(line), &e))
		seqs = append(seqs, e.Seq)
	}
	require.Len(t, seqs, 300)
	for i, seq := range seqs {
		assert.Equal(t, int64(i+1), seq)
	}
}

type syncBuffer struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	delay time.Duration
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	time.Sleep(b.delay)
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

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

func TestUIOpenSendsNoPresence(t *testing.T) {
	srv, _ := testutil.NewRPCServer(t)
	sections := internalsdui.NewSections([]internalsdui.Section{{SectionDef: internalsdui.SectionDef{ID: "echo", Title: "Echo"}, Plugin: "echo"}})
	routes := internalsdui.NewRoutes([]internalsdui.ScreenRoute{{ScreenDef: internalsdui.ScreenDef{ID: "echo.list"}, Plugin: "echo"}})
	sup := plugin.NewSupervisor(srv, testutil.ShortDirs(t), slog.New(slog.DiscardHandler))
	srv.SetUI(internalsdui.NewStore(), sections, routes, internalsdui.NewScreenStore(), plugin.NewRouter(sup))
	serve(t, srv)
	var p workspace.Workspace
	require.NoError(t, json.Unmarshal(run(t, "workspace", "create", "demo", "--json"), &p))
	var stdout syncBuffer
	root := cli.NewRoot(&stdout, &stdout)
	root.SetArgs([]string{"ui", "open", "echo.list", "--workspace", p.ID})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- root.ExecuteContext(ctx) }()
	testutil.Eventually(t, func() bool { return strings.Contains(stdout.String(), `"error":"This section could not be shown"`) }, 3*time.Second)
	dirs, err := paths.Resolve()
	require.NoError(t, err)
	c, err := rpc.Dial(t.Context(), dirs.CoreSocket())
	require.NoError(t, err)
	defer c.Close()
	var present []string
	require.NoError(t, c.Call(t.Context(), "ui.presence", struct{}{}, &present))
	assert.Empty(t, present)
	cancel()
	require.NoError(t, <-done)
}
