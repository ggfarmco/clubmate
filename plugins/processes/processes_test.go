package main_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/session"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

func TestAutoKillToggle(t *testing.T) {
	h := testutil.NewPluginHarness(t, testutil.BuildPluginDir(t, "clubmate/plugins/processes", "plugins/processes/plugin.json"))
	p := h.CreateWorkspace(t, "demo")
	require.NoError(t, h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": p.ID}, nil))
	orphan := testutil.StartOrphanSession(t, h.Svc, p.ID)
	h.WaitSlot(t, p.ID, "processes.main", func(n sdui.Node) bool { return n.Type == "stack" })
	h.Event(t, p.ID, "processes.main", "autokill", "autokill", true)
	testutil.Eventually(t, func() bool { return !testutil.Alive(orphan) }, 12*time.Second)
	testutil.WaitEvents(t, h.Bus, "processes.killed", func(events []bus.Event) bool {
		return len(events) == 1 && strings.Contains(string(events[0].Payload), p.ID)
	})
}

func TestAutoKillSweepsAStoredWorkspaceNobodyOpened(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	h := testutil.NewHarness(t)
	p := h.CreateWorkspace(t, "demo")
	require.NoError(t, h.KV.Set(t.Context(), "processes", "autokill/"+p.ID, json.RawMessage("true")))
	orphan := testutil.StartOrphanSession(t, h.Svc, p.ID)

	h.Start(t, testutil.BuildPluginDir(t, "clubmate/plugins/processes", "plugins/processes/plugin.json"))

	testutil.Eventually(t, func() bool { return !testutil.Alive(orphan) }, 15*time.Second)
}

func TestMainRendersOnlyWhileVisible(t *testing.T) {
	h := testutil.NewPluginHarness(t, testutil.BuildPluginDir(t, "clubmate/plugins/processes", "plugins/processes/plugin.json"))
	p := h.CreateWorkspace(t, "demo")
	c := h.Client(t)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": p.ID}, nil))
	slotRev := func(slot string) int64 {
		var views []internalsdui.SlotView
		require.NoError(t, c.Call(t.Context(), "ui.get", map[string]string{"workspaceId": p.ID}, &views))
		for _, v := range views {
			if v.Slot == slot {
				return v.Rev
			}
		}
		return 0
	}
	rev := func() int64 { return slotRev("processes.main") }
	section := func(id string) {
		require.NoError(t, c.Call(t.Context(), "ui.state.set", map[string]any{"workspaceId": p.ID, "state": map[string]string{"section": id}}, nil))
	}
	h.WaitSlot(t, p.ID, "processes.main", func(n sdui.Node) bool { return n.Type == "stack" })
	section("terminals")
	last, changed := rev(), time.Now()
	require.True(t, testutil.Poll(func() bool {
		if r := rev(); r != last {
			last, changed = r, time.Now()
		}
		return time.Since(changed) > 2*time.Second
	}, 10*time.Second), "processes.main kept rendering after it was hidden")
	hidden, sidebar := rev(), slotRev("processes.sidebar")
	testutil.Never(t, func() bool { return rev() != hidden || slotRev("processes.sidebar") != sidebar }, 2500*time.Millisecond)
	section("processes")
	testutil.Eventually(t, func() bool { return rev() > hidden+1 }, 5*time.Second)
}

func TestInitRendersOnlyOpenWorkspaces(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	h := testutil.NewHarness(t)
	p := h.CreateWorkspace(t, "demo")
	h.Start(t, testutil.BuildPluginDir(t, "clubmate/plugins/processes", "plugins/processes/plugin.json"))
	c := h.Client(t)
	testutil.Eventually(t, func() bool {
		events, err := h.Bus.Read(t.Context(), "processes.ready", 0, 1)
		return err == nil && len(events) == 1
	}, 5*time.Second)
	testutil.Never(t, func() bool {
		var views []internalsdui.SlotView
		require.NoError(t, c.Call(t.Context(), "ui.get", map[string]string{"workspaceId": p.ID}, &views))
		return len(views) > 0
	}, 1500*time.Millisecond)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": p.ID}, nil))
	h.WaitSlot(t, p.ID, "processes.main", func(n sdui.Node) bool { return n.Type == "stack" })
}

func TestSelectedSessionClearedWhenItEnds(t *testing.T) {
	h := testutil.NewPluginHarness(t, testutil.BuildPluginDir(t, "clubmate/plugins/processes", "plugins/processes/plugin.json"))
	p := h.CreateWorkspace(t, "demo")
	require.NoError(t, h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": p.ID}, nil))
	sess, err := h.Svc.CreateSession(t.Context(), session.CreateRequest{WorkspaceID: p.ID, Command: []string{"/bin/sh", "-c", "sleep 300"}})
	require.NoError(t, err)
	selected := func(id string) func(sdui.Node) bool {
		return func(n sdui.Node) bool { return n.Props["selected"] == id }
	}
	stored := func() bool {
		_, found, err := h.KV.Get(t.Context(), "processes", "selected/"+p.ID)
		require.NoError(t, err)
		return found
	}
	h.WaitSlot(t, p.ID, "processes.sidebar", func(n sdui.Node) bool { return strings.Contains(fmt.Sprint(n.Props["items"]), sess.ID) })
	h.Event(t, p.ID, "processes.sidebar", "sessions", "select", sess.ID)
	h.WaitSlot(t, p.ID, "processes.sidebar", selected(sess.ID))
	require.True(t, stored())

	require.NoError(t, h.Svc.KillSession(t.Context(), sess.ID))
	testutil.Eventually(t, func() bool { return h.Svc.RemoveSession(t.Context(), sess.ID) == nil }, 5*time.Second)
	h.WaitSlot(t, p.ID, "processes.sidebar", selected("all"))
	testutil.Eventually(t, func() bool { return !stored() }, 5*time.Second)
}

func TestSessionGroupsPublishedAsActivities(t *testing.T) {
	h := testutil.NewPluginHarness(t, testutil.BuildPluginDir(t, "clubmate/plugins/processes", "plugins/processes/plugin.json"))
	p := h.CreateWorkspace(t, "demo")
	require.NoError(t, h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": p.ID}, nil))
	s, err := h.Svc.CreateSession(t.Context(), session.CreateRequest{WorkspaceID: p.ID, Title: "sleeper", Command: []string{"/bin/sh", "-c", "sleep 300"}})
	require.NoError(t, err)
	id := "processes:group/" + s.ID
	h.WaitActivities(t, p.ID, "processes", 12*time.Second, func(l []contract.Activity) bool {
		a, ok := testutil.FindActivity(l, id)
		_, all := testutil.FindActivity(l, "processes:all")
		return ok && a.Title == "sleeper" && all
	})
	h.WaitRowActivity(t, p.ID, "processes.sidebar", id)

	require.NoError(t, h.Svc.KillSession(t.Context(), s.ID))
	testutil.Eventually(t, func() bool { return h.Svc.RemoveSession(t.Context(), s.ID) == nil }, 5*time.Second)

	h.WaitActivities(t, p.ID, "processes", 12*time.Second, func(l []contract.Activity) bool {
		_, ok := testutil.FindActivity(l, id)
		return len(l) > 0 && !ok
	})
}
