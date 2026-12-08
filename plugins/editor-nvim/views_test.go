package main_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/session"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const sidebarSlot = "editor-nvim.sidebar"

func sidebarRows(n sdui.Node) []sdui.Item {
	raw, err := json.Marshal(n.Props["items"])
	if err != nil {
		return nil
	}
	var items []sdui.Item
	if json.Unmarshal(raw, &items) != nil {
		return nil
	}
	return items
}

func sidebarLayout(n sdui.Node) []string {
	var out []string
	for _, it := range sidebarRows(n) {
		if it.Section {
			out = append(out, "# "+it.Label)
		} else {
			out = append(out, it.Activity)
		}
	}
	return out
}

func TestNvimSidebarListsEveryWorktree(t *testing.T) {
	e, wt := startWorktreeEditor(t, setup{idle: true})
	e.run(t, "start", map[string]string{"root": wt}, nil)
	layout := func(want ...string) func(sdui.Node) bool {
		return func(n sdui.Node) bool { return slices.Equal(sidebarLayout(n), want) }
	}
	e.h.WaitSlot(t, e.workspaceID, sidebarSlot, layout("# Running", "editor-nvim:"+wt, "# Not started", "editor-nvim:"+e.repo))

	e.h.Event(t, e.workspaceID, sidebarSlot, "worktrees", "select", e.repo)

	n := e.h.WaitSlot(t, e.workspaceID, sidebarSlot, layout("# Running", "editor-nvim:"+e.repo, "editor-nvim:"+wt))
	require.Equal(t, []sdui.MenuEntry{{Action: "quit", Label: "Quit nvim", ClientAction: "quitNvim"}}, sidebarRows(n)[2].Menu)

	e.h.Event(t, e.workspaceID, sidebarSlot, "worktrees", "quit", wt)

	e.h.WaitSlot(t, e.workspaceID, sidebarSlot, layout("# Running", "editor-nvim:"+e.repo, "# Not started", "editor-nvim:"+wt))
}

func TestTwoNvimsInViewsBothRenderState(t *testing.T) {
	e, wt := startWorktreeEditor(t, setup{})
	var started instance
	e.run(t, "start", map[string]string{"root": wt}, &started)
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.screen.set", map[string]any{
		"workspaceId": e.workspaceID, "scratchRoot": e.repo,
		"views": []string{"editor-nvim:" + e.repo, "editor-nvim:" + wt}, "viewsKeys": "editor-nvim:" + e.repo,
	}, nil))
	testutil.Never(t, func() bool { return len(e.running(t)) != 2 }, time.Second)

	require.NoError(t, e.h.Svc.CheckTransitions(t.Context()))
	_ = dial(t, listenSocket(e.h.GetSession(t, started.Session))).Command("cq")
	testutil.Eventually(t, func() bool { return e.h.GetSession(t, started.Session).State != session.StateRunning }, 5*time.Second)
	require.NoError(t, e.h.Svc.CheckTransitions(t.Context()))

	want := []instance{{Root: e.repo, Session: e.sessionID, State: "running"}, {Root: wt, State: "exited"}}
	testutil.WaitEvents(t, e.h.Bus, "editor-nvim.instances", func(ev []bus.Event) bool {
		var last struct {
			Instances []instance `json:"instances"`
		}
		return len(ev) > 0 && json.Unmarshal(ev[len(ev)-1].Payload, &last) == nil && slices.Equal(want, last.Instances)
	})
}
