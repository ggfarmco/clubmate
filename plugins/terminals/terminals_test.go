package main_test

import (
	"context"
	"encoding/json"
	"maps"
	"net"
	"slices"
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

func TestTerminalUIEventRefusesAnAgent(t *testing.T) {
	h := newHarness(t)
	p := h.CreateWorkspace(t, "demo")
	require.NoError(t, h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "terminals.new", "workspaceId": p.ID}, nil))
	main := h.WaitSlot(t, p.ID, "terminals.main", func(n sdui.Node) bool { return n.Type == "surface" })
	sid := main.Props["sessionId"].(string)

	err := h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": p.ID, "slot": "terminals.main", "nodeId": "close", "action": "close", "agent": true, "caller": "agt_0123456789abcdef"}, nil)

	require.ErrorContains(t, err, "user-only")
	testutil.Never(t, func() bool {
		_, err := h.Svc.GetSession(t.Context(), sid)
		return err != nil
	}, testutil.Timeout(300*time.Millisecond))
}

func TestTerminalExitPublished(t *testing.T) {
	h := newHarness(t)
	p := h.CreateWorkspace(t, "demo")
	require.NoError(t, h.Svc.CheckTransitions(t.Context()))
	first := newTerminal(t, h, p.ID, nil)
	exitShell(t, h, first.Session)

	exited := published(t, h, p.ID, func(list []terminal) bool { return len(list) == 1 && list[0].Exited })[0]
	assert.Equal(t, first.Session, exited.Session)
	h.WaitSlot(t, p.ID, "terminals.main", func(n sdui.Node) bool { return contains(n, "button") })

	run(t, h, p.ID, "terminals.restart", map[string]any{"id": first.ID}, nil)

	again := published(t, h, p.ID, func(list []terminal) bool { return len(list) == 1 && !list[0].Exited })[0]
	assert.Equal(t, first.ID, again.ID)
	assert.NotEqual(t, first.Session, again.Session)
	h.WaitSessionGone(t, first.Session)
}

func TestTerminalRootSurvivesRestart(t *testing.T) {
	h := newHarness(t)
	p := h.CreateWorkspace(t, "demo")
	require.NoError(t, h.Svc.CheckTransitions(t.Context()))
	made := newTerminal(t, h, p.ID, nil)
	run(t, h, p.ID, "terminals.rename", map[string]any{"id": made.ID, "title": "dev server"}, nil)
	for _, command := range []string{"terminals.rename", "terminals.restart"} {
		params := map[string]any{"id": command, "workspaceId": p.ID, "caller": "agt_x", "args": map[string]any{"id": made.ID, "title": "x"}}
		require.ErrorContains(t, h.Client(t).Call(t.Context(), "command.run", params, nil), "user-only")
	}
	before := instances(t, h, p.ID)

	require.NoError(t, h.Sup.Restart("terminals"))
	testutil.WaitEvents(t, h.Bus, "terminals.ready", func(ev []bus.Event) bool { return len(ev) == 2 })

	after := instances(t, h, p.ID)
	require.Len(t, after, 1)
	assert.Equal(t, "dev server", after[0].Title)
	assert.Equal(t, before, after)
}

type created struct {
	Session string `json:"session"`
	ID      string `json:"id"`
}

type terminal struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Root     string `json:"root"`
	Session  string `json:"session"`
	Exited   bool   `json:"exited"`
	LastUsed int64  `json:"lastUsed"`
}

func run(t *testing.T, h *testutil.PluginHarness, workspaceID, command string, args map[string]any, out any) {
	t.Helper()
	require.NoError(t, h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": command, "workspaceId": workspaceID, "args": args}, out))
}

func newTerminal(t *testing.T, h *testutil.PluginHarness, workspaceID string, args map[string]any) created {
	t.Helper()
	h.WaitSlot(t, workspaceID, "terminals.sidebar", func(sdui.Node) bool { return true })
	var out created
	run(t, h, workspaceID, "terminals.new", args, &out)
	return out
}

func instances(t *testing.T, h *testutil.PluginHarness, workspaceID string) []terminal {
	t.Helper()
	var out []terminal
	run(t, h, workspaceID, "terminals.instances", nil, &out)
	return out
}

func published(t *testing.T, h *testutil.PluginHarness, workspaceID string, ok func([]terminal) bool) []terminal {
	t.Helper()
	var list []terminal
	testutil.WaitEvents(t, h.Bus, "terminals.instances", func(events []bus.Event) bool {
		for _, ev := range slices.Backward(events) {
			var got struct {
				Workspace string     `json:"workspace"`
				Instances []terminal `json:"instances"`
			}
			if json.Unmarshal(ev.Payload, &got) == nil && got.Workspace == workspaceID {
				list = got.Instances
				return ok(list)
			}
		}
		return false
	})
	return list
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
	var out created
	require.NoError(t, c.Call(t.Context(), "command.run", map[string]any{"id": "terminals.new", "workspaceId": p.ID}, &out))
	deadline := time.After(testutil.Timeout(2 * time.Second))
	for {
		select {
		case n := <-c.Notifications():
			if n.Method != "ui.focus" {
				continue
			}
			var got struct{ Section, Slot, Node string }
			require.NoError(t, json.Unmarshal(n.Params, &got))
			assert.Equal(t, "terminals", got.Section)
			assert.Equal(t, "terminals.main", got.Slot)
			assert.Equal(t, out.ID, got.Node)
			return
		case <-deadline:
			t.Fatal("no ui.focus notification")
		}
	}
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
