package macui_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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

	assert.Equal(t, []string{"menu Backlog"}, in.key("cmd+5"))

	in.eventually("Backlog is picked and its tree has the keys", func() bool {
		w := in.snapshot().main()
		h := w.node("sidebar.header")
		focused := w.find(func(e element) bool {
			return strings.HasPrefix(e.ID, "tasks#") && slices.Contains(strings.Fields(e.Role), "focused")
		})
		return h != nil && h.Label == "Backlog" && !in.selected("dock#agents") && focused != nil
	})
	in.pointer("click", "dock#agents")
	in.eventually("a click on a slot picks that plugin", func() bool {
		h := in.snapshot().main().node("sidebar.header")
		return in.selected("dock#agents") && h != nil && h.Label == "Agents"
	})
}

func TestDockIconsKeepTheirPixels(t *testing.T) {
	in := start(t, "macui-chrome-dock-stays", "")
	in.focusPlugin("agents", "agents.sidebar")
	dock := func(size string) (map[string]rect, *window) {
		w := in.snapshotAt(size).main()
		at := map[string]rect{}
		for _, e := range w.elements {
			if e.ID == "dock" || strings.HasPrefix(e.ID, "dock#") || e.ID == "dock.more" {
				f := e.Frame
				f.Y = 0
				at[e.ID] = f
			}
		}
		return at, w
	}
	stays := func(what, size string, want map[string]rect, ok func(w *window) bool) {
		t.Helper()
		in.eventually(what, func() bool {
			at, w := dock(size)
			return ok(w) && maps.Equal(at, want)
		})
	}
	shown := func(w *window) bool { return w.has("sidebar.header") && !w.has("sidebar.drawer") }
	hidden := func(w *window) bool { return !w.has("sidebar.header") }
	var narrow map[string]rect
	in.eventually("the dock is as wide as the default sidebar with its gaps", func() bool {
		narrow, _ = dock("1280x800")
		return len(narrow) > 2 && narrow["dock"].Width == 272
	})

	in.key("ctrl+cmd+s")
	stays("the sidebar is hidden", "1280x800", narrow, hidden)
	stays("the window is narrow, the drawer closed", "800x600", narrow, hidden)
	in.key("ctrl+cmd+s")
	stays("the drawer ends above the band", "800x600", narrow, func(w *window) bool {
		d := w.node("sidebar.drawer")
		return d != nil && d.Frame.Y+d.Frame.Height == w.node("statusbar").Frame.Y
	})
	in.key("ctrl+cmd+s")
	in.snapshotAt("1280x800")
	in.key("ctrl+cmd+s")
	stays("the sidebar is back", "1280x800", narrow, shown)

	in.pointer("drag", "agents.sidebar/resize", "statusbar.keys")
	var wide map[string]rect
	in.eventually("a 320 pt sidebar gives the dock room for one more icon", func() bool {
		wide, _ = dock("1280x800")
		return wide["dock"].Width == 336 && len(wide) > len(narrow)
	})
	in.key("ctrl+cmd+s")
	stays("the wide dock keeps its icons with the sidebar hidden", "800x600", wide, hidden)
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
		want := ""
		if n := slots + 1 + i; n <= 9 {
			want = fmt.Sprintf("⌘%d", n)
		}
		assert.Equal(t, want, row.Key, row.Title)
	}
	in.key("ctrl+cmd+s")
	shown := in.snapshot().main().screen()
	in.key(fmt.Sprintf("cmd+%d", slots+1))
	in.eventually("the More plugin's screen is in front", func() bool {
		return in.snapshot().main().screen() != shown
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

func TestSidebarHiddenPerPlugin(t *testing.T) {
	in := start(t, "macui-chrome-sidebar-per-plugin", "")
	in.focusPlugin("agents", "agents.sidebar")
	in.key("ctrl+cmd+s")
	in.eventually("the Agents sidebar hides", func() bool { return !in.snapshot().main().has("sidebar.header") })

	in.cm("command", "run", "ui.focus", "section=editor-nvim", "slot=editor-nvim.main")
	nvim := ""
	in.eventually("the Neovim screen keeps its own sidebar shown", func() bool {
		w := in.snapshot().main()
		h := w.node("sidebar.header")
		nvim = w.screen()
		return h != nil && h.Label != "Agents"
	})

	in.cm("command", "run", "ui.focus", "section=agents", "slot=agents.main")
	in.eventually("back on Agents its sidebar is still hidden", func() bool {
		w := in.snapshot().main()
		return w.screen() != nvim && !w.has("sidebar.header")
	})
}
