package plugin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/core"
	"clubmate/internal/plugin"
	"clubmate/internal/proc"
	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
)

func TestSupervisorStartsPluginThatCallsCore(t *testing.T) {
	h := testutil.NewHarness(t)
	sub, err := h.Bus.Subscribe("echo.ready", 0)
	require.NoError(t, err)
	t.Cleanup(sub.Close)
	h.Start(t, testutil.EchoPluginDir(t))
	select {
	case ev := <-sub.C():
		assert.Equal(t, "plugin:echo", ev.Source)
	case <-time.After(testutil.Timeout(5 * time.Second)):
		t.Fatal("echo plugin never reported ready")
	}
	require.Len(t, h.Sup.Statuses(), 1)
	testutil.Eventually(t, func() bool { return h.Sup.Statuses()[0].State == "running" }, 5*time.Second)
}

func TestSupervisorCreatesPluginRuntimeDir(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDir(t))
	testutil.Eventually(t, func() bool { return len(h.Sup.PIDs()) == 1 }, 5*time.Second)
	info, err := os.Stat(h.Dirs.PluginRuntime("echo"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())
}

func TestSupervisorGivesUpOnCrashLoop(t *testing.T) {
	t.Setenv("ECHO_CRASH", "1")
	h := testutil.NewHarness(t, plugin.WithBackoff(10*time.Millisecond), plugin.WithCrashLimit(5, time.Minute))
	sub, err := h.Bus.Subscribe(plugin.ChangedTopic, 0)
	require.NoError(t, err)
	t.Cleanup(sub.Close)
	h.Start(t, testutil.EchoPluginDir(t))
	for range 5 {
		select {
		case <-sub.C():
		case <-time.After(testutil.Timeout(5 * time.Second)):
			t.Fatal("no plugin.changed after a crash")
		}
	}
	assert.Equal(t, "failed", h.Sup.Statuses()[0].State)
	assert.Equal(t, 5, h.Sup.Statuses()[0].Restarts)
}

func TestPluginsDoNotInheritMarkersAndAreNotInProcessTree(t *testing.T) {
	t.Setenv("CLUBMATE_SESSION_ID", "ses_0123456789abcdef")
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDir(t))
	testutil.Eventually(t, func() bool { return len(h.Sup.PIDs()) == 1 }, 5*time.Second)
	pid := h.Sup.PIDs()[0]
	env, err := proc.ReadEnv(pid)
	require.NoError(t, err)
	assert.NotContains(t, env, "CLUBMATE_SESSION_ID=ses_0123456789abcdef")
	nodes, err := h.Svc.ProcessTree(t.Context(), core.TreeFilter{})
	require.NoError(t, err)
	for _, n := range nodes {
		assert.NotEqual(t, pid, n.Process.PID)
	}
}

func TestPluginsGetResourcesDir(t *testing.T) {
	h := testutil.NewHarness(t, plugin.WithResourcesDir("/x/Resources"))
	h.Start(t, testutil.EchoPluginDir(t))
	testutil.Eventually(t, func() bool { return len(h.Sup.PIDs()) == 1 }, 5*time.Second)
	env, err := proc.ReadEnv(h.Sup.PIDs()[0])
	require.NoError(t, err)
	assert.Contains(t, env, "CLUBMATE_RESOURCES=/x/Resources")
}

func TestSupervisorKillsLeftoverProcessGroupWhenPluginExits(t *testing.T) {
	t.Setenv("ECHO_FORK_SLEEP", "1")
	h := testutil.NewHarness(t, plugin.WithBackoff(time.Minute))
	sub, err := h.Bus.Subscribe("echo.forked", 0)
	require.NoError(t, err)
	t.Cleanup(sub.Close)
	h.Start(t, testutil.EchoPluginDir(t))
	var forked struct {
		PID int `json:"pid"`
	}
	select {
	case ev := <-sub.C():
		require.NoError(t, json.Unmarshal(ev.Payload, &forked))
	case <-time.After(testutil.Timeout(5 * time.Second)):
		t.Fatal("echo plugin never forked")
	}
	t.Cleanup(func() { _ = syscall.Kill(forked.PID, syscall.SIGKILL) })
	testutil.Eventually(t, func() bool { return h.Sup.Statuses()[0].State == "backoff" }, 5*time.Second)
	testutil.Eventually(t, func() bool { return !testutil.Alive(forked.PID) }, 5*time.Second)
}

func TestKillGroupRepeatsUntilTheGroupIsEmpty(t *testing.T) {
	var calls []int
	plugin.SetKillpg(t, func(pid int, sig syscall.Signal) error {
		calls = append(calls, pid)
		if len(calls) < 3 {
			return nil
		}
		return syscall.ESRCH
	})

	plugin.KillGroup(42)

	assert.Equal(t, []int{-42, -42, -42}, calls)
}

func TestStopDoesNotHangOnWedgedPlugin(t *testing.T) {
	testutil.NeedPS(t)
	t.Setenv("ECHO_WEDGE", "1")
	h := testutil.NewHarness(t, plugin.WithBackoff(time.Minute))
	sub, err := h.Bus.Subscribe("echo.ready", 0)
	require.NoError(t, err)
	t.Cleanup(sub.Close)
	h.Start(t, testutil.EchoPluginDir(t))
	select {
	case <-sub.C():
	case <-time.After(testutil.Timeout(5 * time.Second)):
		t.Fatal("echo plugin never reported ready")
	}
	require.Len(t, h.Sup.PIDs(), 1)
	pid := h.Sup.PIDs()[0]
	testutil.Eventually(t, func() bool {
		out, _ := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
		return strings.HasPrefix(strings.TrimSpace(string(out)), "T")
	}, 5*time.Second)
	for i := range 40 {
		h.CreateWorkspace(t, fmt.Sprintf("%d-%s", i, strings.Repeat("x", 4000)))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stopped := make(chan struct{})
	go func() {
		h.Sup.Stop(ctx)
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(testutil.Timeout(15 * time.Second)):
		t.Fatal("Stop hung on wedged plugin")
	}
	assert.False(t, testutil.Alive(pid))
}

func TestSupervisorRestartsPluginThatStopsAnsweringPing(t *testing.T) {
	h := testutil.NewHarness(t, plugin.WithLiveness(50*time.Millisecond, 50*time.Millisecond, 3), plugin.WithBackoff(10*time.Millisecond))
	h.Start(t, testutil.EchoPluginDir(t))
	testutil.Eventually(t, func() bool { return h.Sup.Statuses()[0].State == "running" }, 5*time.Second)
	testutil.Never(t, func() bool { return h.Sup.Statuses()[0].Restarts != 0 }, 300*time.Millisecond)
	pid := h.Sup.PIDs()[0]
	require.NoError(t, syscall.Kill(pid, syscall.SIGSTOP))
	testutil.Eventually(t, func() bool {
		st := h.Sup.Statuses()[0]
		return st.Restarts == 1 && st.State == "running" && st.PID != pid
	}, 5*time.Second)
	assert.Contains(t, h.Sup.Statuses()[0].LastError, "plugin.ping")
	assert.False(t, testutil.Alive(pid))
}

func TestRestartReplacesRunningPlugin(t *testing.T) {
	h := testutil.NewHarness(t)
	p := h.CreateWorkspace(t, "demo")
	h.Start(t, testutil.EchoPluginDir(t))
	c := h.Client(t)
	testutil.Eventually(t, func() bool { return h.Sup.Statuses()[0].State == "running" }, 5*time.Second)
	old := h.Sup.Statuses()[0].PID
	require.NoError(t, c.Call(t.Context(), "plugin.restart", map[string]string{"id": "echo"}, nil))
	testutil.Eventually(t, func() bool {
		st := h.Sup.Statuses()[0]
		return st.State == "running" && st.PID != old
	}, 5*time.Second)
	assert.False(t, testutil.Alive(old))
	assert.Zero(t, h.Sup.Statuses()[0].Restarts)
	var payloads []string
	testutil.Eventually(t, func() bool {
		events, err := h.Bus.Read(t.Context(), plugin.ChangedTopic, 0, 10)
		require.NoError(t, err)
		payloads = payloads[:0]
		for _, ev := range events {
			payloads = append(payloads, string(ev.Payload))
		}
		return len(payloads) >= 3
	}, 5*time.Second)
	assert.Equal(t, []string{`{"id":"echo","running":true,"enabled":true}`, `{"id":"echo","running":false,"enabled":true}`, `{"id":"echo","running":true,"enabled":true}`}, payloads)
	var echoed map[string]any
	require.NoError(t, c.Call(t.Context(), "command.run", map[string]any{"id": "echo.say", "workspaceId": p.ID, "args": map[string]any{"text": "hi"}}, &echoed))
	assert.Equal(t, "echo", echoed["plugin"])
	err := c.Call(t.Context(), "plugin.restart", map[string]string{"id": "nope"}, nil)
	assert.ErrorIs(t, err, rpc.ErrNotFound)
}

func TestRestartRevivesFailedPlugin(t *testing.T) {
	t.Setenv("ECHO_CRASH", "1")
	h := testutil.NewHarness(t, plugin.WithBackoff(10*time.Millisecond), plugin.WithCrashLimit(2, time.Minute))
	h.Start(t, testutil.EchoPluginDir(t))
	testutil.Eventually(t, func() bool { return h.Sup.Statuses()[0].State == "failed" }, 5*time.Second)
	t.Setenv("ECHO_CRASH", "0")
	require.NoError(t, h.Sup.Restart("echo"))
	testutil.Eventually(t, func() bool { return h.Sup.Statuses()[0].State == "running" }, 5*time.Second)
	assert.Empty(t, h.Sup.Statuses()[0].LastError)
}
