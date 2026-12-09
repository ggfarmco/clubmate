package macui_test

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (w *window) parts() []element {
	var found []element
	for _, e := range w.elements {
		if strings.HasPrefix(e.ID, "part#") && !strings.Contains(e.ID, "/") {
			found = append(found, e)
		}
	}
	return found
}

func (w *window) tabs() []element {
	var found []element
	for _, e := range w.elements {
		if strings.HasPrefix(e.ID, "tab#") && !strings.Contains(e.ID, "/") {
			found = append(found, e)
		}
	}
	return found
}

func (w *window) hints() []string {
	var found []element
	for _, e := range w.elements {
		if e.Role == "hint" {
			found = append(found, e)
		}
	}
	slices.SortFunc(found, func(a, b element) int { return cmp.Compare(a.Frame.X, b.Frame.X) })
	labels := make([]string, 0, len(found))
	for _, e := range found {
		labels = append(labels, e.Label)
	}
	return labels
}

func (w *window) keysPart() *element {
	return w.find(func(e element) bool {
		return strings.HasPrefix(e.ID, "part#") && !strings.Contains(e.ID, "/") && strings.Contains(e.Role, "focused")
	})
}

func (w *window) padShown() bool {
	return w.find(func(e element) bool {
		return strings.HasPrefix(e.ID, "tab#") && strings.HasSuffix(e.ID, "/pocket") && e.Role == "pocket raised" && w.frontTab() != nil && strings.HasPrefix(e.ID, w.frontTab().ID+"/")
	}) != nil
}

func (w *window) frontTab() *element {
	return w.find(func(e element) bool {
		return strings.HasPrefix(e.ID, "tab#") && !strings.Contains(e.ID, "/") && strings.Contains(e.Role, "selected")
	})
}

func (in *instance) partCount(n int) {
	in.t.Helper()
	in.eventually("the tab has parts", func() bool { return len(in.snapshot().main().parts()) == n })
}

func (in *instance) keysInPart() string {
	in.t.Helper()
	var id string
	in.eventually("a part has the keys", func() bool {
		p := in.snapshot().main().keysPart()
		if p != nil {
			id = p.ID
		}
		return p != nil
	})
	return id
}

func TestSplitRightDownAndLimit(t *testing.T) {
	in := start(t, "macui-container-split", "")
	in.partCount(1)
	first := in.keysInPart()

	in.key("cmd+opt+\\")
	in.partCount(2)
	right := in.keysInPart()
	in.key("cmd+opt+shift+\\")
	in.partCount(3)
	below := in.keysInPart()

	w := in.snapshot().main()
	a, b, c := w.node(first), w.node(right), w.node(below)
	require.NotNil(t, a)
	require.NotNil(t, b)
	require.NotNil(t, c)
	assert.Greater(t, b.Frame.X, a.Frame.X+a.Frame.Width-1, "split right puts the new part at the right")
	assert.Greater(t, c.Frame.Y, b.Frame.Y+b.Frame.Height-1, "split down puts the new part below the part with the keys")
	assert.InDelta(t, b.Frame.X, c.Frame.X, 1)
	assert.True(t, w.has("divider#1") && w.has("divider#2"))

	in.key("cmd+opt+\\")
	in.partCount(4)
	in.key("cmd+opt+shift+\\")

	in.eventually("a fifth split is refused with the note", func() bool {
		return in.statusBar("statusbar.hints") == "4 parts is the limit · ⌘W closes one"
	})
	w = in.snapshot().main()
	assert.Len(t, w.parts(), 4)
	keys := in.keysInPart()
	assert.Equal(t, "tag keys", w.node(keys+"/tag").Role, "the part with the keys has its own name tag")
	assert.False(t, w.has(keys+"/split-right"), "the part buttons are only in an open name tag, not in the front tab")
	assert.True(t, w.has(first+"/tag") && w.has(right+"/tag"), "every other part shows a name tag")
	in.openTag(keys, "split-right", "Split right dim")
	in.look("container-four-1280", "1280x800")
}

func TestTabsNewCloseGoTo(t *testing.T) {
	in := start(t, "macui-container-tabs", "")
	in.eventually("one tab", func() bool { return len(in.snapshot().main().tabs()) == 1 })

	in.key("cmd+t")
	in.key("cmd+t")
	in.eventually("three tabs, the third in front", func() bool {
		w := in.snapshot().main()
		f := w.frontTab()
		return len(w.tabs()) == 3 && f != nil && f.ID == "tab#3"
	})

	in.key("cmd+1")
	in.eventually("cmd+1 brings tab 1 in front", func() bool {
		f := in.snapshot().main().frontTab()
		return f != nil && f.ID == "tab#1"
	})
	in.key("cmd+shift+]")
	in.eventually("cmd+shift+] goes to the next tab", func() bool {
		f := in.snapshot().main().frontTab()
		return f != nil && f.ID == "tab#2"
	})
	in.key("cmd+9")
	in.eventually("cmd+9 goes to the last tab", func() bool {
		f := in.snapshot().main().frontTab()
		return f != nil && f.ID == "tab#3"
	})
	in.key("cmd+shift+[")
	in.eventually("cmd+shift+[ goes to the previous tab", func() bool {
		f := in.snapshot().main().frontTab()
		return f != nil && f.ID == "tab#2"
	})

	in.key("cmd+shift+w")
	in.eventually("cmd+shift+w closes tab 2 and the tab at its left comes in front", func() bool {
		w := in.snapshot().main()
		f := w.frontTab()
		return len(w.tabs()) == 2 && f != nil && f.ID == "tab#1"
	})

	in.pointer("click", "tab.new")
	in.eventually("+ makes a tab", func() bool { return len(in.snapshot().main().tabs()) == 3 })
	in.pointer("click", "tab#2/close")
	in.eventually("the x on a tab closes it", func() bool { return len(in.snapshot().main().tabs()) == 2 })
	in.look("container-tabs-1280", "1280x800")
}

func TestHeldModifiersShowKeyDigits(t *testing.T) {
	in := start(t, "macui-container-key-hints", "")
	in.key("cmd+t")
	in.eventually("two tabs", func() bool { return len(in.snapshot().main().tabs()) == 2 })

	in.key("hold:cmd")
	in.eventually("⌘ held shows a digit on each tab and J on the pocket in front", func() bool {
		return slices.Equal(in.snapshot().main().hints(), []string{"1", "2", "J"})
	})
	in.key("release")
	in.eventually("the release hides the digits", func() bool { return len(in.snapshot().main().hints()) == 0 })

	in.key("hold:cmd+opt")
	in.eventually("⌥⌘ held shows a digit on each dock slot", func() bool {
		hints := in.snapshot().main().hints()
		return len(hints) > 0 && hints[0] == "1"
	})
	in.pointer("click", "tabs/drag")
	in.eventually("a click hides the digits", func() bool { return len(in.snapshot().main().hints()) == 0 })
}

func TestZoom(t *testing.T) {
	in := start(t, "macui-container-zoom", "")
	in.partCount(1)
	first := in.keysInPart()
	in.key("cmd+opt+\\")
	in.partCount(2)
	second := in.keysInPart()

	in.key("cmd+opt+return")
	in.eventually("zoom shows only the part with the keys, at full size", func() bool {
		w := in.snapshot().main()
		p := w.node(second)
		tabs := w.node("tabs")
		return len(w.parts()) == 1 && p != nil && tabs != nil && p.Frame.Width >= tabs.Frame.Width-1
	})
	in.eventually("the resting tag of a zoomed part shows Zoom back", func() bool { return in.snapshot().main().has(second + "/unzoom") })
	in.pointer("click", second+"/unzoom")
	in.partCount(2)
	in.key("cmd+opt+return")
	in.partCount(1)

	in.key("cmd+opt+left")
	in.eventually("a part-walk key ends the zoom and moves the keys", func() bool {
		w := in.snapshot().main()
		k := w.keysPart()
		return len(w.parts()) == 2 && k != nil && k.ID == first
	})

	in.key("cmd+opt+return")
	in.partCount(1)
	in.key("cmd+opt+shift+\\")
	in.eventually("a split ends the zoom", func() bool { return len(in.snapshot().main().parts()) == 3 })
}

func (in *instance) openTag(part, button, label string) {
	in.t.Helper()
	in.eventually("hover opens the name tag of "+part+" with "+label, func() bool {
		in.pointer("hover", part+"/tag")
		n := in.snapshot().main().node(part + "/" + button)
		return n != nil && n.Label == label
	})
}

func (w *window) partOf(activity string) *element {
	return w.find(func(e element) bool {
		return strings.HasPrefix(e.ID, "part#") && !strings.Contains(e.ID, "/") && e.Label == activity
	})
}

func (w *window) surfaceIn(part *element) *element {
	if part == nil {
		return nil
	}
	return w.find(func(e element) bool {
		return strings.HasPrefix(e.ID, "terminal-") && e.Frame.Width > 0 &&
			e.Frame.X >= part.Frame.X-1 && e.Frame.X+e.Frame.Width <= part.Frame.X+part.Frame.Width+1 &&
			e.Frame.Y >= part.Frame.Y-1 && e.Frame.Y+e.Frame.Height <= part.Frame.Y+part.Frame.Height+1
	})
}

func (in *instance) startNvimFromRow(root string) {
	in.t.Helper()
	row := "sessions#wt:" + root
	in.eventually("the worktree row starts or shows its nvim", func() bool {
		for _, item := range []string{"Start nvim", "Show nvim"} {
			if _, err := in.run("--json", "ui", "menu", row, item, "--context"); err == nil {
				return true
			}
		}
		return false
	})
}

func TestSameSessionInTwoTabs(t *testing.T) {
	in := start(t, "macui-container-two-tabs", "")
	in.focusPlugin("agents", "agents.sidebar")
	before := in.sessions()
	in.cm("command", "run", "agents.new")
	s := in.added(before)
	activity := "agents:session/" + s.ID
	in.eventually("the new session fills the empty part", func() bool { return in.snapshot().main().partOf(activity) != nil })

	in.key("cmd+t")
	in.eventually("the new tab is empty", func() bool {
		w := in.snapshot().main()
		f := w.frontTab()
		return f != nil && f.ID == "tab#2" && w.partOf(activity) == nil
	})
	in.pointer("click", "sessions#"+s.ID)

	in.eventually("tab 2 shows the same session with its prompt", func() bool {
		w := in.snapshot().main()
		return w.partOf(activity) != nil && w.has(s.ID+"/composer/0")
	})
	in.key("cmd+1")
	in.eventually("tab 1 still shows it", func() bool {
		w := in.snapshot().main()
		f := w.frontTab()
		return f != nil && f.ID == "tab#1" && w.partOf(activity) != nil && w.has(s.ID+"/composer/0")
	})
	in.pointer("click", s.ID+"/composer/0")
	in.focusIn(s.ID)
}

func TestSessionControlsSitInTheKeysTag(t *testing.T) {
	in := start(t, "macui-container-one-header", "")
	session := in.sessionIn()

	in.eventually("the front tab shows the session's title, and the part has no header row", func() bool {
		w := in.snapshot().main()
		part, title, tabs := w.partOf("agents:session/"+session), w.node("tab#1/title"), w.node("tabs")
		return part != nil && title != nil && tabs != nil && !w.has(part.ID+"/header") && title.Frame.Width > 0 &&
			title.Frame.Y >= tabs.Frame.Y && title.Frame.Y+title.Frame.Height <= tabs.Frame.Y+tabs.Frame.Height+1
	})
	in.eventually("the session's controls left the front tab: they show only in the open tag of the part with the keys", func() bool {
		w := in.snapshot().main()
		part := w.partOf("agents:session/" + session)
		if part == nil {
			return false
		}
		tag := w.node(part.ID + "/tag")
		return tag != nil && tag.Role == "tag keys" && !w.has("header.details")
	})
	in.look("container-session-1280", "1280x800")
}

func TestNvimDockSlotShowsEveryWorktreeAndStartsOne(t *testing.T) {
	in := start(t, "macui-container-nvim-sidebar", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")

	in.pointer("click", "dock#editor-nvim")
	in.eventually("the nvim sidebar lists the worktree that has no nvim and the part stays empty", func() bool {
		w := in.snapshot().main()
		parts := w.parts()
		return w.has("worktrees#"+side) && len(parts) == 1 && parts[0].Label == "empty"
	})
	in.pointer("click", "worktrees#"+side)

	in.eventually("a click on the row starts that nvim in the part", func() bool {
		w := in.snapshot().main()
		return w.surfaceIn(w.partOf("editor-nvim:"+side)) != nil
	})
}

func TestTwoWorktreeNvimsInOneTab(t *testing.T) {
	in := start(t, "macui-container-two-nvims", "")
	one := in.worktree(in.repo, "one", "2026-11-03T10:00:00")
	two := in.worktree(in.repo, "two", "2026-11-03T11:00:00")
	in.focusPlugin("agents", "agents.sidebar")
	in.cm("command", "run", "agents.new", "worktree="+one)
	in.cm("command", "run", "agents.new", "worktree="+two)

	in.startNvimFromRow(one)
	in.eventually("the nvim of one is drawn in its part", func() bool {
		w := in.snapshot().main()
		return w.surfaceIn(w.partOf("editor-nvim:"+one)) != nil
	})
	in.key("cmd+opt+\\")
	in.eventually("a new empty part has the keys", func() bool {
		k := in.snapshot().main().keysPart()
		return k != nil && k.Label == "empty"
	})
	in.startNvimFromRow(two)

	in.eventually("both nvims are drawn, each in its own part", func() bool {
		w := in.snapshot().main()
		a, b := w.surfaceIn(w.partOf("editor-nvim:"+one)), w.surfaceIn(w.partOf("editor-nvim:"+two))
		return a != nil && b != nil && a.ID != b.ID
	})
	in.look("container-two-nvims-1280", "1280x800")
}

func TestNvimDrawnInOnePlace(t *testing.T) {
	in := start(t, "macui-container-nvim-once", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	in.focusPlugin("agents", "agents.sidebar")
	in.cm("command", "run", "agents.new", "worktree="+side)
	in.startNvimFromRow(side)
	var surface string
	in.eventually("the nvim is drawn in the tab", func() bool {
		w := in.snapshot().main()
		if s := w.surfaceIn(w.partOf("editor-nvim:" + side)); s != nil {
			surface = s.ID
		}
		return surface != ""
	})

	in.key("cmd+j")
	in.eventually("the pad is in front", func() bool { return in.snapshot().main().padShown() })
	in.startNvimFromRow(side)
	in.eventually("asking for the nvim from the pad brings back its place in the tab, drawn once", func() bool {
		w := in.snapshot().main()
		part, k := w.partOf("editor-nvim:"+side), w.keysPart()
		s := w.surfaceIn(part)
		return !w.padShown() && s != nil && s.ID == surface && k != nil && k.ID == part.ID
	})
}

func TestWalkFromSessionToIdleNvimAndBackStartsIt(t *testing.T) {
	in := start(t, "macui-container-walk-idle", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	session := in.sessionIn("worktree=" + side)
	in.startNvimFromRow(side)
	nvim := "editor-nvim:" + side
	in.eventually("the nvim runs at the right of the session", func() bool {
		w := in.snapshot().main()
		return w.surfaceIn(w.partOf(nvim)) != nil
	})
	var nvims []struct {
		Session string `json:"session"`
	}
	in.json(&nvims, "command", "run", "editor-nvim.instances")
	for _, n := range nvims {
		in.cm("session", "kill", n.Session)
	}
	in.cm("plugin", "restart", "editor-nvim")
	in.eventually("the nvim part says nvim is not running", func() bool {
		w := in.snapshot().main()
		return w.partOf(nvim) != nil && w.has("pane.state/action") && w.surfaceIn(w.partOf(nvim)) == nil
	})

	in.key("cmd+opt+left")
	in.focusIn(session)
	in.key("cmd+opt+right")
	in.eventually("the idle nvim part has the keys", func() bool {
		k := in.snapshot().main().keysPart()
		return k != nil && k.Label == nvim
	})
	in.key("return")

	in.eventually("return starts the nvim in its part with the keys", func() bool {
		s := in.snapshot()
		return s.main().surfaceIn(s.main().partOf(nvim)) != nil && s.key().Responder == "TerminalSurfaceView"
	})
}

func tile(part string) string {
	return "tile#" + strings.TrimPrefix(part, "part#")
}

func TestNarrowOnePartAtATime(t *testing.T) {
	in := start(t, "macui-container-narrow", "")
	in.partCount(1)
	first := in.keysInPart()
	in.key("cmd+opt+\\")
	in.partCount(2)
	second := in.keysInPart()

	in.eventually("under 1000 pt only the part with the keys shows, at full width", func() bool {
		w := in.snapshotAt("800x800").main()
		p := w.node(second)
		tabs := w.node("tabs")
		return len(w.parts()) == 1 && p != nil && tabs != nil && p.Frame.Width >= tabs.Frame.Width-1 && w.has(tile(first)) && w.has(tile(second))
	})
	assert.False(t, in.snapshot().main().has(second+"/zoom"), "no zoom button under 1000 pt")

	in.key("cmd+opt+left")
	in.eventually("the part keys step to the other part", func() bool {
		w := in.snapshot().main()
		return len(w.parts()) == 1 && w.has(first)
	})
	in.pointer("click", tile(second))
	in.eventually("a tile switches to its part", func() bool {
		w := in.snapshot().main()
		return len(w.parts()) == 1 && w.has(second)
	})
	in.look("container-narrow-800", "800x800")

	in.eventually("at 1000 pt and more the parts show as laid out", func() bool {
		return len(in.snapshotAt("1280x800").main().parts()) == 2
	})
}

func TestAsideShowsInItsSessionPartAndCmdWHidesIt(t *testing.T) {
	in := start(t, "macui-container-aside", asideScript)
	in.focusPlugin("agents", "agents.sidebar")
	var spawned struct {
		Session string `json:"session"`
	}
	in.json(&spawned, "agent", "spawn", "Ask about lists")
	in.show(spawned.Session)
	card := spawned.Session + "/elicitation/elicitation-2"
	in.eventually("the question card shows", func() bool { return in.snapshot().main().has(card + "/submit") })
	before := in.sessions()
	in.cm("ui", "menu", card+"/f/0#Add an SDUI prop", "Ask aside", "--context")
	aside := in.added(before).ID

	in.eventually("the aside shows at the right inside its session's part", func() bool {
		w := in.snapshot().main()
		part, edge := w.partOf("agents:session/"+spawned.Session), w.node("agents.aside/resize")
		return part != nil && edge != nil && w.has(aside+"/asideFull") && edge.Frame.X > part.Frame.X && edge.Frame.X < part.Frame.X+part.Frame.Width
	})
	in.look("container-aside-1280", "1280x800")
	in.pointer("click", aside+"/composer/0")
	in.focusIn(aside)
	in.key("cmd+w")

	in.eventually("cmd+w hides the aside and the part stays with its session", func() bool {
		w := in.snapshot().main()
		return !w.has(aside+"/asideFull") && w.has(card+"/submit") && w.partOf("agents:session/"+spawned.Session) != nil
	})
}

func TestWikiEditOpensNvimBesideThePage(t *testing.T) {
	in := start(t, "macui-container-wiki-edit", "")
	args, err := json.Marshal(map[string]string{"page": "a.md", "content": "# A\n\nBody.\n", "summary": "seed"})
	require.NoError(t, err)
	in.cm("command", "run", "wiki.write", "--args", string(args))
	in.focusPlugin("wiki", "wiki.sidebar")
	row := func() *element {
		return in.snapshot().main().find(func(e element) bool { return strings.HasPrefix(e.ID, "pages#") && strings.HasSuffix(e.ID, "/a.md") })
	}
	in.eventually("the page is listed", func() bool { return row() != nil })
	in.pointer("click", row().ID)
	in.eventually("the page shows with Edit", func() bool { return in.snapshot().main().label("button", "Edit") != nil })

	in.pointer("click", "edit")

	in.eventually("nvim opens at the right of the page with the keys", func() bool {
		s := in.snapshot()
		w := s.main()
		k := w.keysPart()
		return len(w.parts()) == 2 && k != nil && strings.HasPrefix(k.Label, "editor-nvim:") && w.surfaceIn(k) != nil && s.key().Responder == "TerminalSurfaceView"
	})
}
