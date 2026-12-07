package macui_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBellInSidebarHeader(t *testing.T) {
	in := start(t, "macui-chrome-bell", "")
	in.focusPlugin("agents", "agents.sidebar")
	_, err := in.run("notify", "--session", "agt_0000000000000001", "--title", "Note", "Message")
	require.NoError(t, err)
	in.eventually("the bell in the sidebar header counts the note of a session not on screen", func() bool {
		main := in.snapshot().main()
		bell, header := main.node("sidebar.bell"), main.node("sidebar.header")
		return bell != nil && header != nil && bell.Label == "1" && bell.Frame.Y >= header.Frame.Y && bell.Frame.Y+bell.Frame.Height <= header.Frame.Y+header.Frame.Height
	})

	in.key("shift+cmd+i")

	in.eventually("the inbox opens", func() bool {
		p := in.snapshot().kind("popover")
		return p != nil && p.has("inbox.list")
	})
}

func TestWindowDragsFromTheTabBar(t *testing.T) {
	in := start(t, "macui-chrome-drag", "")
	in.focusPlugin("agents", "agents.sidebar")
	in.key("ctrl+cmd+s")
	in.eventually("the tab bar shows the sidebar button", func() bool { return in.snapshot().main().has("tabs/sidebar") })

	assert.Equal(t, "WindowDragView", in.pointer("hover", "tabs/drag").View)
}

func TestSidebarHideButton(t *testing.T) {
	in := start(t, "macui-chrome-hide", "")
	in.focusPlugin("agents", "agents.sidebar")

	in.pointer("click", "sidebar.hide")
	in.eventually("the sidebar hides and the tab bar shows the show button", func() bool {
		w := in.snapshot().main()
		return !w.has("sidebar.header") && w.has("tabs/sidebar")
	})
	in.pointer("click", "tabs/sidebar")
	in.eventually("the show button brings the sidebar back", func() bool {
		w := in.snapshot().main()
		return w.has("sidebar.hide") && !w.has("tabs/sidebar")
	})
}

func TestDockPicksPluginTree(t *testing.T) {
	in := start(t, "macui-chrome-dock", "")
	in.cm("command", "run", "backlog.add", "title=Fix the flaky test", "status=todo")
	in.focusPlugin("agents", "agents.sidebar")

	assert.Equal(t, []string{"menu Backlog"}, in.key("cmd+opt+4"))

	in.eventually("Backlog is picked in the dock and its tree has the keys", func() bool {
		w := in.snapshot().main()
		focused := w.find(func(e element) bool {
			return strings.HasPrefix(e.ID, "tasks#") && slices.Contains(strings.Fields(e.Role), "focused")
		})
		return in.selected("dock#backlog") && !in.selected("dock#agents") && focused != nil
	})
	in.pointer("click", "dock#agents")
	in.eventually("a click on a slot picks that plugin", func() bool {
		h := in.snapshot().main().node("sidebar.header")
		return in.selected("dock#agents") && h != nil && h.Label == "Agents"
	})
}

func TestMoreRowsCarryTheirDockKey(t *testing.T) {
	in := start(t, "macui-chrome-more", "")
	in.focusPlugin("agents", "agents.sidebar")
	slots := 0
	in.eventually("the dock has its slots and More", func() bool {
		w := in.snapshot().main()
		slots = 0
		for _, e := range w.elements {
			if strings.HasPrefix(e.ID, "dock#") {
				slots++
			}
		}
		return slots > 0 && w.has("dock.more")
	})

	rows := in.pointer("menu", "dock.more").Menu

	require.NotEmpty(t, rows)
	for i, row := range rows {
		assert.Equal(t, fmt.Sprintf("⌥⌘%d", slots+1+i), row.Key, row.Title)
	}
	in.key("ctrl+cmd+s")
	assert.Equal(t, []string{"menu " + rows[0].Title}, in.key(fmt.Sprintf("cmd+opt+%d", slots+1)))
	in.eventually("one press opens the More plugin as a drawer and leaves it open", func() bool {
		h := in.snapshot().main().node("sidebar.header")
		return h != nil && h.Label == rows[0].Title
	})
}

func TestBandOneHeight(t *testing.T) {
	in := start(t, "macui-chrome-band", "")
	in.focusPlugin("agents", "agents.sidebar")

	in.eventually("the dock and the status line are one 28 pt band", func() bool {
		w := in.snapshot().main()
		dock, status := w.node("dock"), w.node("statusbar")
		return dock != nil && status != nil && dock.Frame.Y == status.Frame.Y && dock.Frame.Height == 28 && status.Frame.Height == 28 && dock.Frame.X+dock.Frame.Width <= status.Frame.X
	})
}

func TestNeedYouOnlyWhenSidebarHidden(t *testing.T) {
	in := start(t, "macui-chrome-needs", permissionScript)
	in.focusPlugin("agents", "agents.sidebar")
	spawn := func(prompt string) string {
		var spawned struct {
			Session string `json:"session"`
		}
		in.json(&spawned, "agent", "spawn", prompt)
		require.NotEmpty(t, spawned.Session)
		in.eventually(prompt+" waits for a permission", func() bool {
			return slices.ContainsFunc(in.sessions(), func(s session) bool { return s.ID == spawned.Session && s.Status == "waiting" })
		})
		return spawned.Session
	}
	first, second := spawn("Wait one"), spawn("Wait two")
	in.eventually("the sidebar lists both in Needs you", func() bool {
		w := in.snapshot().main()
		return w.has("sessions#mirror:"+first) && w.has("sessions#mirror:"+second)
	})
	assert.False(t, in.snapshot().main().has("statusbar.needs"), "the sidebar shows them, so the status line does not")
	in.cm("command", "run", "ui.focus", "section=editor-nvim", "slot=editor-nvim.main")

	in.key("ctrl+cmd+s")
	in.eventually("the status line counts them", func() bool {
		n := in.snapshot().main().node("statusbar.needs")
		return n != nil && n.Label == "2 need you"
	})
	in.pointer("click", "statusbar.needs")

	in.eventually("the list shows them in the plugin's order", func() bool {
		p := in.snapshot().kind("popover")
		if p == nil {
			return false
		}
		a, b := p.node("needs.list#mirror:"+first), p.node("needs.list#mirror:"+second)
		return a != nil && b != nil && a.Frame.Y < b.Frame.Y
	})
	in.pointer("click", "needs.list#mirror:"+first)
	in.eventually("a click shows that session in the main pane over the Neovim page", func() bool {
		return in.snapshot().main().hasPrefix(first + "/")
	})
}

func TestTaskShowsInMainPaneSessionStaysSelected(t *testing.T) {
	in := start(t, "macui-chrome-pages", "")
	in.cm("command", "run", "backlog.add", "title=Fix the flaky test", "status=todo")
	in.focusPlugin("agents", "agents.sidebar")
	before := in.sessions()
	in.cm("command", "run", "agents.new")
	s := in.added(before)
	in.focusIn(s.ID)
	composer := s.ID + "/composer/0"

	in.key("cmd+opt+4")
	in.eventually("Backlog's tree is in the sidebar and the session stays in the main pane", func() bool {
		w := in.snapshot().main()
		return w.has("tasks#1") && w.has(composer)
	})
	in.key("esc")
	in.focusIn(s.ID)
	in.pointer("click", "tasks#1")
	in.eventually("the task shows in the main pane", func() bool {
		w := in.snapshot().main()
		return w.has("start") && !w.has(composer)
	})
	in.key("cmd+opt+1")
	in.eventually("the session stays selected and the task stays in the main pane", func() bool {
		w := in.snapshot().main()
		return in.selected("sessions#"+s.ID) && w.has("start")
	})
}
