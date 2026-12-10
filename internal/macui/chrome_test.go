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

func TestHiddenSidebarShowsLightsInTheCorner(t *testing.T) {
	in := start(t, "macui-chrome-hide", "")
	in.focusPlugin("agents", "agents.sidebar")

	var hide, close rect
	in.eventually("the hide button follows the window buttons in the sidebar header", func() bool {
		w := in.snapshot().main()
		h, c, z := w.node("sidebar.hide"), w.node("window.close"), w.node("window.zoom")
		if h == nil || c == nil || z == nil {
			return false
		}
		hide, close = h.Frame, c.Frame
		return h.Frame.X == z.Frame.X+z.Frame.Width+8
	})
	in.pointer("click", "sidebar.hide")
	in.eventually("the sidebar hides, no window button shows and the status line has no sidebar button", func() bool {
		w := in.snapshot().main()
		return !w.has("sidebar.header") && !w.has("corner.lights") && !w.has("statusbar.sidebar")
	})
	in.look("chrome-hidden-1280", "1280x800")
	in.eventually("the pointer in the corner shows the window buttons and the show button on the pixel of the hide button", func() bool {
		in.pointer("hover", "screen.main", "--at", "20,20")
		w := in.snapshot().main()
		show, c := w.node("corner.sidebar"), w.node("window.close")
		return w.has("corner.lights") && show != nil && c != nil && show.Frame == hide && c.Frame == close
	})
	in.look("chrome-corner-1280", "1280x800")
	in.pointer("click", "corner.sidebar")
	in.eventually("the button brings the sidebar back", func() bool {
		w := in.snapshot().main()
		return w.has("sidebar.hide") && !w.has("corner.lights")
	})
}

func TestDockPicksPluginTree(t *testing.T) {
	in := start(t, "macui-chrome-dock", "")
	in.cm("command", "run", "backlog.add", "title=Fix the flaky test", "status=todo")
	in.focusPlugin("agents", "agents.sidebar")

	assert.Equal(t, []string{"menu Backlog"}, in.key("cmd+4"))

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
		assert.Equal(t, fmt.Sprintf("⌘%d", slots+1+i), row.Key, row.Title)
	}
	in.key("ctrl+cmd+s")
	shown := in.snapshot().main().screen()
	assert.Equal(t, []string{"menu " + rows[0].Title}, in.key(fmt.Sprintf("cmd+%d", slots+1)))
	in.eventually("the More plugin's screen is in front and the sidebar stays hidden", func() bool {
		w := in.snapshot().main()
		return w.screen() != shown && !w.has("sidebar.header")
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
	in.key("j", "k", "return")
	in.eventually("j k and ↩ show that session", func() bool {
		return in.snapshot().main().hasPrefix(first + "/")
	})
}
