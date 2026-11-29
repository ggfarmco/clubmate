package main_test

import (
	"context"
	"encoding/json"
	"maps"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/session"
	"clubmate/internal/testutil"
	"clubmate/internal/wire"
	"clubmate/pkg/sdui"
)

func TestTerminalsLifecycle(t *testing.T) {
	h := newHarness(t)
	repo, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{repo, t.TempDir()})
	require.NoError(t, err)
	sidebar := h.WaitSlot(t, p.ID, "terminals.sidebar", func(n sdui.Node) bool { return contains(n, "empty") })
	assert.Equal(t, "stack", sidebar.Type)
	require.NoError(t, h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "terminals.new", "workspaceId": p.ID}, nil))
	main := h.WaitSlot(t, p.ID, "terminals.main", func(n sdui.Node) bool { return n.Type == "surface" })
	sid := main.Props["sessionId"].(string)
	s := h.GetSession(t, sid)
	assert.Equal(t, "terminals", s.Owner)
	assert.Equal(t, "Terminal 1", s.Title)
	assert.Equal(t, repo, s.Cwd)
	h.Event(t, p.ID, "terminals.main", "close", "close", nil)
	h.WaitSlot(t, p.ID, "terminals.main", func(n sdui.Node) bool { return n.Type == "empty" })
	h.WaitSessionGone(t, sid)
	other := p.Folders[1].Path
	require.NoError(t, h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "terminals.new", "workspaceId": p.ID, "args": map[string]string{"cwd": other}}, nil))
	main = h.WaitSlot(t, p.ID, "terminals.main", func(n sdui.Node) bool { return n.Type == "surface" })
	assert.Equal(t, other, h.GetSession(t, main.Props["sessionId"].(string)).Cwd)
}

func TestTerminalPathHasTools(t *testing.T) {
	dir := t.TempDir()
	tools := filepath.Join(dir, "tools")
	out := filepath.Join(dir, "path")
	sh := filepath.Join(dir, "sh")
	require.NoError(t, os.Mkdir(tools, 0o700))
	require.NoError(t, os.WriteFile(sh, []byte("#!/bin/sh\nprintf '%s' \"$PATH\" > "+out+"\nexec sleep 30\n"), 0o700))
	t.Setenv("CLUBMATE_RESOURCES", dir)
	t.Setenv("SHELL", sh)
	h := testutil.NewHarness(t)
	h.Start(t, testutil.BuildPluginDir(t, "clubmate/plugins/terminals", "plugins/terminals/plugin.json"))
	p := h.CreateWorkspace(t, "demo")
	h.WaitSlot(t, p.ID, "terminals.sidebar", func(n sdui.Node) bool { return contains(n, "empty") })
	require.NoError(t, h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "terminals.new", "workspaceId": p.ID}, nil))
	var path []byte
	testutil.Eventually(t, func() bool {
		var err error
		path, err = os.ReadFile(out)
		return err == nil && len(path) > 0
	}, 5*time.Second)
	assert.True(t, strings.HasSuffix(string(path), ":"+tools), string(path))
}

func TestExitedShellRespawnsAtOnceAndQuickSecondExitShowsRestart(t *testing.T) {
	h := newHarness(t)
	p := h.CreateWorkspace(t, "demo")
	require.NoError(t, h.Svc.CheckTransitions(t.Context()))
	h.WaitSlot(t, p.ID, "terminals.sidebar", func(n sdui.Node) bool { return contains(n, "empty") })
	h.Event(t, p.ID, "terminals.sidebar", "new", "new", nil)
	first := surface(t, h, p.ID, "")
	exitShell(t, h, first)

	second := surface(t, h, p.ID, first)
	assert.Equal(t, "Terminal 1", h.GetSession(t, second).Title)
	h.WaitSessionGone(t, first)

	exitShell(t, h, second)
	h.WaitSlot(t, p.ID, "terminals.main", func(n sdui.Node) bool { return contains(n, "button") })
	h.Event(t, p.ID, "terminals.main", "restart", "restart", nil)
	third := surface(t, h, p.ID, second)
	assert.Equal(t, "Terminal 1", h.GetSession(t, third).Title)
	h.WaitSessionGone(t, second)
}

func TestCommandTerminalStaysExitedAfterPluginRestart(t *testing.T) {
	h := newHarness(t)
	p := h.CreateWorkspace(t, "demo")
	require.NoError(t, h.Svc.CheckTransitions(t.Context()))
	var out struct {
		Session string `json:"session"`
	}
	args := map[string]any{"command": []string{"cat"}, "title": "Install Node"}
	require.NoError(t, h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "terminals.new", "workspaceId": p.ID, "args": args}, &out))
	surface(t, h, p.ID, "")

	require.NoError(t, h.Sup.Restart("terminals"))
	testutil.WaitEvents(t, h.Bus, "terminals.ready", func(ev []bus.Event) bool { return len(ev) == 2 })
	_, _ = h.Svc.SendSession(t.Context(), out.Session, "\x04", false)
	testutil.Eventually(t, func() bool { return h.GetSession(t, out.Session).State != session.StateRunning }, 5*time.Second)
	require.NoError(t, h.Svc.CheckTransitions(t.Context()))

	h.WaitSlot(t, p.ID, "terminals.main", func(n sdui.Node) bool { return contains(n, "button") })
	testutil.Never(t, func() bool {
		sessions, err := h.Svc.ListSessions(t.Context(), session.ListFilter{WorkspaceID: p.ID})
		return err != nil || len(sessions) != 1
	}, time.Second)
}

func surface(t *testing.T, h *testutil.PluginHarness, workspaceID, not string) string {
	t.Helper()
	n := h.WaitSlot(t, workspaceID, "terminals.main", func(n sdui.Node) bool { return n.Type == "surface" && n.Props["sessionId"] != not })
	return n.Props["sessionId"].(string)
}

func exitShell(t *testing.T, h *testutil.PluginHarness, id string) {
	t.Helper()
	_, _ = h.Svc.SendSession(t.Context(), id, "exit", true)
	testutil.Eventually(t, func() bool {
		s, err := h.Svc.GetSession(t.Context(), id)
		return err != nil || s.State != session.StateRunning
	}, 5*time.Second)
	require.NoError(t, h.Svc.CheckTransitions(t.Context()))
}

func TestNewTerminalFocusesMainSlot(t *testing.T) {
	h := newHarness(t)
	p := h.CreateWorkspace(t, "demo")
	h.WaitSlot(t, p.ID, "terminals.sidebar", func(n sdui.Node) bool { return contains(n, "empty") })
	c := h.Client(t)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": p.ID}, nil))
	require.NoError(t, c.Call(t.Context(), "command.run", map[string]any{"id": "terminals.new", "workspaceId": p.ID}, nil))
	deadline := time.After(testutil.Timeout(2 * time.Second))
	for {
		select {
		case n := <-c.Notifications():
			if n.Method != "ui.focus" {
				continue
			}
			var got struct{ Section, Slot string }
			require.NoError(t, json.Unmarshal(n.Params, &got))
			assert.Equal(t, "terminals", got.Section)
			assert.Equal(t, "terminals.main", got.Slot)
			return
		case <-deadline:
			t.Fatal("no ui.focus notification")
		}
	}
}

func TestTerminalBusy(t *testing.T) {
	h := newHarness(t)
	p := h.CreateWorkspace(t, "demo")
	h.WaitSlot(t, p.ID, "terminals.sidebar", func(n sdui.Node) bool { return contains(n, "empty") })
	c := h.Client(t)
	require.NoError(t, c.Call(t.Context(), "command.run", map[string]any{"id": "terminals.new", "workspaceId": p.ID}, nil))
	sid := h.WaitSlot(t, p.ID, "terminals.main", func(n sdui.Node) bool { return n.Type == "surface" }).Props["sessionId"].(string)
	t.Cleanup(func() {
		_ = c.Call(context.Background(), "command.run", map[string]any{"id": "terminals.close", "workspaceId": p.ID, "args": map[string]string{"sessionId": sid}}, nil)
		h.WaitSessionGone(t, sid)
	})
	busy := func(want bool, process string) func() bool {
		return func() bool {
			var got struct {
				Busy    bool   `json:"busy"`
				Process string `json:"process"`
			}
			err := c.Call(t.Context(), "command.run", map[string]any{"id": "terminals.busy", "workspaceId": p.ID, "args": map[string]string{"sessionId": sid}}, &got)
			return err == nil && got.Busy == want && got.Process == process
		}
	}
	testutil.Eventually(t, busy(false, ""), 5*time.Second)
	conn, err := net.Dial("unix", h.Dirs.SessionSocket(sid))
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, wire.WriteFrame(conn, wire.Frame{Type: wire.FrameData, Payload: []byte("sleep 100\n")}))
	testutil.Eventually(t, busy(true, "sleep"), 5*time.Second)
}

func TestBellBadgeClearsOnSelect(t *testing.T) {
	h := newHarness(t)
	p := h.CreateWorkspace(t, "demo")
	h.WaitSlot(t, p.ID, "terminals.sidebar", func(n sdui.Node) bool { return contains(n, "empty") })
	c := h.Client(t)
	var ids []string
	for range 2 {
		require.NoError(t, c.Call(t.Context(), "command.run", map[string]any{"id": "terminals.new", "workspaceId": p.ID}, nil))
		ids = append(ids, h.WaitSlot(t, p.ID, "terminals.main", func(n sdui.Node) bool {
			return n.Type == "surface" && (len(ids) == 0 || n.Props["sessionId"] != ids[0])
		}).Props["sessionId"].(string))
	}
	t.Cleanup(func() {
		for _, sid := range ids {
			_ = c.Call(context.Background(), "command.run", map[string]any{"id": "terminals.close", "workspaceId": p.ID, "args": map[string]string{"sessionId": sid}}, nil)
			h.WaitSessionGone(t, sid)
		}
	})
	conn, err := net.Dial("unix", h.Dirs.SessionSocket(ids[0]))
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, wire.WriteFrame(conn, wire.Frame{Type: wire.FrameData, Payload: []byte("printf '\\a'\n")}))
	h.WaitSlot(t, p.ID, "terminals.sidebar", func(n sdui.Node) bool { return badgeOf(n, ids[0]) == "bell" })
	h.Event(t, p.ID, "terminals.sidebar", "terminals", "select", ids[0])
	h.WaitSlot(t, p.ID, "terminals.sidebar", func(n sdui.Node) bool { return badgeOf(n, ids[0]) == "" })
}

func badgeOf(n sdui.Node, id string) string {
	for _, c := range n.Children {
		items, _ := c.Props["items"].([]any)
		for _, it := range items {
			if m, _ := it.(map[string]any); m["id"] == id {
				badge, _ := m["badge"].(string)
				return badge
			}
		}
	}
	return ""
}

func newHarness(t *testing.T) *testutil.PluginHarness {
	t.Helper()
	return testutil.NewPluginHarness(t, testutil.BuildPluginDir(t, "clubmate/plugins/terminals", "plugins/terminals/plugin.json"))
}

func contains(n sdui.Node, typ string) bool {
	if n.Type == typ {
		return true
	}
	for _, c := range n.Children {
		if contains(c, typ) {
			return true
		}
	}
	return false
}

func TestNewTerminalRunsCommandWithTitle(t *testing.T) {
	h := newHarness(t)
	p := h.CreateWorkspace(t, "demo")
	var out struct {
		Session string `json:"session"`
	}
	args := map[string]any{"command": []string{"/bin/sh", "-c", "exit 0"}, "title": "Install Node"}
	require.NoError(t, h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "terminals.new", "workspaceId": p.ID, "args": args}, &out))
	require.NotEmpty(t, out.Session)
	s := h.GetSession(t, out.Session)
	assert.Equal(t, "Install Node", s.Title)
	assert.Equal(t, []string{"/bin/sh", "-c", "exit 0"}, s.Command)

	for _, from := range []map[string]any{{"agent": true}, {"caller": "agt_x"}} {
		params := map[string]any{"id": "terminals.new", "workspaceId": p.ID, "args": args}
		maps.Copy(params, from)
		require.ErrorContains(t, h.Client(t).Call(t.Context(), "command.run", params, nil), "user-only")
	}
}
