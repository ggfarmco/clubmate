package cli_test

import (
	"archive/zip"
	"bufio"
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
	"clubmate/pkg/sdui"
)

func startCore(t *testing.T) *bus.Bus {
	t.Helper()
	dirs := testutil.ShortDirs(t)
	srv, b := testutil.NewRPCServerIn(t, dirs)
	serveIn(t, srv, dirs)
	return b
}

func startCoreWithUI(t *testing.T) *internalsdui.Store {
	t.Helper()
	srv, _ := testutil.NewRPCServer(t)
	store := internalsdui.NewStore()
	sections := internalsdui.NewSections([]internalsdui.Section{{SectionDef: internalsdui.SectionDef{ID: "echo", Title: "Echo"}, Plugin: "echo"}})
	sup := plugin.NewSupervisor(srv, testutil.ShortDirs(t), slog.New(slog.DiscardHandler))
	srv.SetUI(store, sections, internalsdui.NewRoutes(nil), internalsdui.NewScreenStore(), plugin.NewRouter(sup))
	serve(t, srv)
	return store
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

func TestVersionCommand(t *testing.T) {
	prevVersion, prevCommit := buildinfo.Version, buildinfo.Commit
	buildinfo.Version, buildinfo.Commit = "1.2.3", "abcdef0123"
	t.Cleanup(func() { buildinfo.Version, buildinfo.Commit = prevVersion, prevCommit })
	assert.Equal(t, "1.2.3 (abcdef0)\n", string(run(t, "version")))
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

func TestWorkspaceCreateAndListJSON(t *testing.T) {
	startCore(t)
	repo := t.TempDir()
	out := run(t, "workspace", "create", "demo", "--repo", repo, "--json")
	var p workspace.Workspace
	require.NoError(t, json.Unmarshal(out, &p))
	assert.Equal(t, "demo", p.Name)
	var list []workspace.Workspace
	require.NoError(t, json.Unmarshal(run(t, "workspace", "list", "--json"), &list))
	assert.Len(t, list, 1)
}

func TestAttachToExitedSessionReportsExitCode(t *testing.T) {
	startCore(t)
	var p workspace.Workspace
	require.NoError(t, json.Unmarshal(run(t, "workspace", "create", "demo", "--json"), &p))
	sid := strings.TrimSpace(string(run(t, "session", "create", "--workspace", p.ID, "--", "sh", "-c", "exit 3")))
	testutil.Eventually(t, func() bool {
		var list []session.Session
		return json.Unmarshal(run(t, "session", "list", "--json"), &list) == nil && len(list) == 1 && list[0].State == session.StateExited
	}, 3*time.Second)
	var stdout, stderr bytes.Buffer
	root := cli.NewRoot(&stdout, &stderr)
	root.SetArgs([]string{"attach", sid})
	var exit *cli.ExitError
	require.ErrorAs(t, root.Execute(), &exit)
	assert.Equal(t, 3, exit.Code)
	assert.Equal(t, "session "+sid+" exited (code 3)\n", stderr.String())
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

func TestAttachExitsQuietlyOnSIGHUP(t *testing.T) {
	startCore(t)
	var p workspace.Workspace
	require.NoError(t, json.Unmarshal(run(t, "workspace", "create", "demo", "--json"), &p))
	sid := strings.TrimSpace(string(run(t, "session", "create", "--workspace", p.ID, "--", "sh", "-c", "exec cat")))
	dirs, err := paths.Resolve()
	require.NoError(t, err)
	testutil.Eventually(t, func() bool {
		_, err := os.Stat(dirs.SessionSocket(sid))
		return err == nil
	}, 3*time.Second)
	cmd := exec.Command(testutil.BuildBinary(t, "clubmate/cmd/clubmate"), "attach", sid)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	_, err = stdin.Write([]byte("ping\n"))
	require.NoError(t, err)
	_, err = bufio.NewReader(stdout).ReadString('\n')
	require.NoError(t, err)
	require.NoError(t, cmd.Process.Signal(syscall.SIGHUP))
	require.NoError(t, cmd.Wait(), stderr.String())
	assert.Empty(t, stderr.String())
}

func TestSessionRemoveCommand(t *testing.T) {
	startCore(t)
	var p workspace.Workspace
	require.NoError(t, json.Unmarshal(run(t, "workspace", "create", "demo", "--json"), &p))
	sid := strings.TrimSpace(string(run(t, "session", "create", "--workspace", p.ID, "--", "true")))
	testutil.Eventually(t, func() bool {
		var list []session.Session
		return json.Unmarshal(run(t, "session", "list", "--json"), &list) == nil && len(list) == 1 && list[0].State == session.StateExited
	}, 3*time.Second)
	run(t, "session", "remove", sid)
	assert.JSONEq(t, `[]`, string(run(t, "session", "list", "--json")))
}

func TestBusPublishAndRead(t *testing.T) {
	startCore(t)
	run(t, "bus", "publish", "demo.x", `{"a":1}`, "--json")
	out := strings.TrimSpace(string(run(t, "bus", "read", "demo.*", "--json")))
	require.NotContains(t, out, "\n")
	assert.Contains(t, out, `"demo.x"`)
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

func TestUIDumpPrintsOutline(t *testing.T) {
	store := startCoreWithUI(t)
	var p workspace.Workspace
	require.NoError(t, json.Unmarshal(run(t, "workspace", "create", "demo", "--json"), &p))
	_, err := store.Render(t.Context(), p.ID, "echo.main", "echo", sdui.VStack(sdui.Text("hello"), sdui.Toggle("on", true)))
	require.NoError(t, err)
	want := "echo.main rev=1 owner=echo\n" +
		"  stack direction=vertical\n" +
		"    text text=hello\n" +
		"    toggle#on value=true\n"
	assert.Equal(t, want, string(run(t, "ui", "dump", "--workspace", p.ID)))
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

func TestCoreStartStatusStop(t *testing.T) {
	clubmate := coreCLI(t)

	out, code := clubmate("core", "status")
	assert.Equal(t, 3, code)
	assert.Equal(t, "not running\n", out)

	out, code = clubmate("core", "stop")
	assert.Equal(t, 3, code)
	assert.Equal(t, "not running\n", out)

	out, code = clubmate("core", "start")
	assert.Equal(t, 0, code)
	assert.Regexp(t, `^started pid=\d+\n$`, out)

	out, code = clubmate("core", "status")
	assert.Equal(t, 0, code)
	assert.Regexp(t, `^running pid=\d+ version=\S+\n$`, out)

	out, code = clubmate("core", "start")
	assert.Equal(t, 0, code)
	assert.Equal(t, "already running\n", out)

	_, code = clubmate("core", "stop")
	assert.Equal(t, 0, code)

	out, code = clubmate("core", "start")
	assert.Equal(t, 0, code)
	assert.Regexp(t, `^started pid=\d+\n$`, out)

	_, code = clubmate("core", "stop")
	assert.Equal(t, 0, code)

	_, code = clubmate("core", "status")
	assert.Equal(t, 3, code)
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

func TestWorkspaceOpenLaunchesAppOnlyWithoutClients(t *testing.T) {
	startCore(t)
	var p workspace.Workspace
	require.NoError(t, json.Unmarshal(run(t, "workspace", "create", "demo", "--json"), &p))
	var launched []string
	open := func() {
		root := cli.NewRootWithLauncher(&bytes.Buffer{}, &bytes.Buffer{}, func(_ context.Context, id string) error {
			launched = append(launched, id)
			return nil
		})
		root.SetArgs([]string{"workspace", "open", "--id", p.ID})
		require.NoError(t, root.Execute())
	}
	t.Setenv("CLUBMATE_TEST_MODE", "1")
	open()
	assert.Empty(t, launched)
	t.Setenv("CLUBMATE_TEST_MODE", "")
	open()
	assert.Equal(t, []string{p.ID}, launched)

	dirs, err := paths.Resolve()
	require.NoError(t, err)
	client, err := rpc.Dial(t.Context(), dirs.CoreSocket())
	require.NoError(t, err)
	t.Cleanup(func() { client.Close() })
	require.NoError(t, client.Call(t.Context(), "client.register", map[string]any{"handles": []string{"workspace.show"}}, nil))
	open()
	assert.Len(t, launched, 1)
	select {
	case n := <-client.Notifications():
		assert.Equal(t, "workspace.show", n.Method)
	case <-time.After(testutil.Timeout(2 * time.Second)):
		t.Fatal("no workspace.open notification")
	}
}

func TestFolderShorthand(t *testing.T) {
	startCore(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	var launched []string
	root := cli.NewRootWithLauncher(&bytes.Buffer{}, &bytes.Buffer{}, func(_ context.Context, id string) error {
		launched = append(launched, id)
		return nil
	})
	root.SetArgs([]string{dir})
	require.NoError(t, root.Execute())
	var list []workspace.Workspace
	require.NoError(t, json.Unmarshal(run(t, "workspace", "list", "--json"), &list))
	require.Len(t, list, 1)
	assert.Equal(t, []string{dir}, list[0].Paths())
	assert.Equal(t, []string{list[0].ID}, launched)

	root.SetArgs([]string{"sesion"})
	assert.EqualError(t, root.Execute(), `unknown command or folder "sesion"`)
}

func TestRootFolderFindsGrownWorkspace(t *testing.T) {
	startCore(t)
	first, added := t.TempDir(), t.TempDir()
	var p workspace.Workspace
	require.NoError(t, json.Unmarshal(run(t, "workspace", "create", "demo", "--repo", first, "--json"), &p))
	run(t, "workspace", "add-folder", p.ID, added)
	var launched []string
	root := cli.NewRootWithLauncher(&bytes.Buffer{}, &bytes.Buffer{}, func(_ context.Context, id string) error {
		launched = append(launched, id)
		return nil
	})
	root.SetArgs([]string{first})
	require.NoError(t, root.Execute())
	assert.Equal(t, []string{p.ID}, launched)
}

func TestWorkspaceCLI(t *testing.T) {
	startCore(t)
	dir := t.TempDir()
	var launched []string
	open := func(args ...string) (string, error) {
		var stdout bytes.Buffer
		root := cli.NewRootWithLauncher(&stdout, &bytes.Buffer{}, func(_ context.Context, id string) error {
			launched = append(launched, id)
			return nil
		})
		root.SetArgs(append([]string{"workspace", "open"}, args...))
		err := root.Execute()
		return strings.TrimSpace(stdout.String()), err
	}
	id, err := open(dir)
	require.NoError(t, err)
	assert.Equal(t, []string{id}, launched)

	dirs, err := paths.Resolve()
	require.NoError(t, err)
	client, err := rpc.Dial(t.Context(), dirs.CoreSocket())
	require.NoError(t, err)
	t.Cleanup(func() { client.Close() })
	require.NoError(t, client.Call(t.Context(), "client.register", map[string]any{"handles": []string{"workspace.show"}}, nil))
	again, err := open(dir)
	require.NoError(t, err)
	assert.Equal(t, id, again)
	assert.Len(t, launched, 1)
	select {
	case n := <-client.Notifications():
		assert.Equal(t, "workspace.show", n.Method)
		assert.JSONEq(t, `{"id":"`+id+`"}`, string(n.Params))
	case <-time.After(testutil.Timeout(2 * time.Second)):
		t.Fatal("no workspace.open notification")
	}
	var list []workspace.Workspace
	require.NoError(t, json.Unmarshal(run(t, "workspace", "list", "--json"), &list))
	require.Len(t, list, 1)
	assert.Equal(t, id, list[0].ID)

	_, err = open(id)
	assert.ErrorContains(t, err, "--id")
}

func TestOpenFolderAndAddToCurrent(t *testing.T) {
	startCore(t)
	first, second := t.TempDir(), t.TempDir()
	var launched []string
	var stdout bytes.Buffer
	root := cli.NewRootWithLauncher(&stdout, &bytes.Buffer{}, func(_ context.Context, id string) error {
		launched = append(launched, id)
		return nil
	})
	root.SetArgs([]string{"open", first})
	require.NoError(t, root.Execute())
	id := strings.TrimSpace(stdout.String())
	assert.Equal(t, []string{id}, launched)

	t.Setenv("CLUBMATE_WORKSPACE_ID", id)
	t.Chdir(second)
	run(t, "add")
	third := t.TempDir()
	var stderr bytes.Buffer
	root = cli.NewRoot(&bytes.Buffer{}, &stderr)
	root.SetArgs([]string{"add", first, third})
	require.NoError(t, root.Execute())
	assert.Contains(t, stderr.String(), "already in the workspace: "+workspace.CanonicalPath(first))
	var p workspace.Workspace
	require.NoError(t, json.Unmarshal(run(t, "workspace", "list", "--json"), &[]*workspace.Workspace{&p}))
	assert.Equal(t, workspace.CanonicalPaths([]string{first, second, third}), p.Paths())

	file := filepath.Join(third, "f")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	root = cli.NewRoot(&bytes.Buffer{}, &bytes.Buffer{})
	root.SetArgs([]string{"workspace", "add-folder", id, file})
	assert.ErrorContains(t, root.Execute(), "is not a folder")
}

func TestCommandRunAgentNeedsApproval(t *testing.T) {
	startCoreWithUI(t)
	var p workspace.Workspace
	require.NoError(t, json.Unmarshal(run(t, "workspace", "create", "demo", "--json"), &p))
	sid := strings.TrimSpace(string(run(t, "session", "create", "--workspace", p.ID, "--", "sh", "-c", "exec cat")))
	var stdout, stderr bytes.Buffer
	root := cli.NewRoot(&stdout, &stderr)
	root.SetArgs([]string{"command", "run", "session.kill", "--workspace", p.ID, "--agent", "--args", `{"id":"` + sid + `"}`})
	assert.ErrorContains(t, root.Execute(), "no app to approve")
}

func TestDiagnosticsWritesZip(t *testing.T) {
	startCore(t)
	out := filepath.Join(t.TempDir(), "report.zip")
	assert.Equal(t, out+"\n", string(run(t, "diagnostics", "-o", out)))
	r, err := zip.OpenReader(out)
	require.NoError(t, err)
	defer r.Close()
	var names []string
	for _, f := range r.File {
		names = append(names, f.Name)
	}
	assert.Contains(t, names, "info.json")
}

func TestDiagnosticsWithoutCore(t *testing.T) {
	dirs := testutil.ShortDirs(t)
	t.Setenv("CLUBMATE_STATE_DIR", dirs.State)
	t.Setenv("CLUBMATE_RUNTIME_DIR", dirs.Runtime)
	require.NoError(t, os.WriteFile(dirs.CoreLog(), []byte("core crashed\n"), 0o600))
	out := filepath.Join(t.TempDir(), "offline.zip")
	run(t, "diagnostics", "-o", out)
	r, err := zip.OpenReader(out)
	require.NoError(t, err)
	defer r.Close()
	files := map[string]string{}
	for _, f := range r.File {
		rc, err := f.Open()
		require.NoError(t, err)
		data, err := io.ReadAll(rc)
		rc.Close()
		require.NoError(t, err)
		files[f.Name] = string(data)
	}
	assert.Equal(t, "core crashed\n", files["logs/core.log"])
	var info map[string]any
	require.NoError(t, json.Unmarshal([]byte(files["info.json"]), &info))
	assert.Equal(t, "unreachable", info["core"])
	assert.NotEmpty(t, info["coreError"])
	assert.Contains(t, files["README.txt"], "core unreachable")
}

func TestDebugPprofWritesProfile(t *testing.T) {
	startCore(t)
	out := filepath.Join(t.TempDir(), "heap.pprof")
	assert.Equal(t, out+"\n", string(run(t, "debug", "pprof", "heap", "-o", out)))
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	assert.Equal(t, []byte{0x1f, 0x8b}, data[:2])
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

func TestUIOpenTakesASlotName(t *testing.T) {
	srv, _ := testutil.NewRPCServer(t)
	sections := internalsdui.NewSections([]internalsdui.Section{{SectionDef: internalsdui.SectionDef{ID: "echo", Title: "Echo"}, Plugin: "echo"}})
	store := internalsdui.NewStore()
	sup := plugin.NewSupervisor(srv, testutil.ShortDirs(t), slog.New(slog.DiscardHandler))
	srv.SetUI(store, sections, internalsdui.NewRoutes(nil), internalsdui.NewScreenStore(), plugin.NewRouter(sup))
	serve(t, srv)
	var p workspace.Workspace
	require.NoError(t, json.Unmarshal(run(t, "workspace", "create", "demo", "--json"), &p))
	_, err := store.Render(t.Context(), p.ID, "echo.main", "echo", sdui.Text("a slot tree"))
	require.NoError(t, err)
	var stdout syncBuffer
	root := cli.NewRoot(&stdout, &stdout)
	root.SetArgs([]string{"ui", "open", "echo.main", "--workspace", p.ID})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- root.ExecuteContext(ctx) }()
	testutil.Eventually(t, func() bool { return strings.Contains(stdout.String(), "a slot tree") }, 3*time.Second)
	cancel()
	require.NoError(t, <-done)
}
