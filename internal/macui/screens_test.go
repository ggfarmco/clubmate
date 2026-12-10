package macui_test

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func (w *window) screen() string {
	if p := w.node("screen.main"); p != nil {
		return p.Label
	}
	return ""
}

func (w *window) mainHasKeys() bool {
	p := w.node("screen.main")
	return p != nil && strings.Contains(p.Role, "focused")
}

func (w *window) columnHasKeys() bool {
	p := w.node("screen.column")
	return p != nil && strings.Contains(p.Role, "focused")
}

func (w *window) surface() *element {
	main := w.node("screen.main")
	if main == nil {
		return nil
	}
	return w.find(func(e element) bool {
		return strings.HasPrefix(e.ID, "terminal-") && e.Frame.Width > 0 &&
			e.Frame.X >= main.Frame.X-1 && e.Frame.X+e.Frame.Width <= main.Frame.X+main.Frame.Width+1 &&
			e.Frame.Y >= main.Frame.Y-1 && e.Frame.Y+e.Frame.Height <= main.Frame.Y+main.Frame.Height+1
	})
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

func (in *instance) shows(activity string) bool {
	in.t.Helper()
	return in.snapshot().main().screen() == activity
}

func (in *instance) nvimHasKeys(root string) func() bool {
	return func() bool {
		s := in.snapshot()
		w := s.main()
		return w.screen() == "editor-nvim:"+root && w.mainHasKeys() && w.surface() != nil && s.key() != nil && s.key().Responder == "TerminalSurfaceView"
	}
}

func (in *instance) openNvim(root string) {
	in.t.Helper()
	in.snapshotAt("1280x800")
	in.key("cmd+j")
	in.eventually("nvim has the keys", in.nvimHasKeys(root))
}

func (in *instance) openTag(tag, shows string) {
	in.t.Helper()
	in.eventually(tag+" opens under the pointer", func() bool {
		if in.snapshot().main().has(shows) {
			return true
		}
		in.pointer("hover", tag)
		return in.snapshot().main().has(shows)
	})
}

func (in *instance) newSession(args ...string) string {
	in.t.Helper()
	before := in.sessions()
	in.cm(append([]string{"command", "run", "agents.new"}, args...)...)
	return in.added(before).ID
}

func (in *instance) waiting(args ...string) string {
	in.t.Helper()
	id := in.newSession(append([]string{"prompt=Wait", "background=true"}, args...)...)
	in.eventually("the session waits for a permission", func() bool {
		return slices.ContainsFunc(in.sessions(), func(s session) bool { return s.ID == id && s.Status == "waiting" })
	})
	return id
}

func TestDockKeysBringEachScreenBackAsItWas(t *testing.T) {
	in := start(t, "macui-screens-dock", "")
	session := in.sessionIn()
	in.key("cmd+3")
	in.eventually("Terminals is in front with nothing started", func() bool {
		w := in.snapshot().main()
		return in.selected("dock#terminals") && w.screen() == "empty" && len(in.terminalList()) == 0
	})
	in.key("opt+cmd+t", "opt+cmd+t")
	made := in.terminalAdded(nil)
	in.eventually("the terminal has the keys", func() bool { return in.shows("terminals:"+made.ID) && in.terminalHasKeys(made.Session) })

	assert.Equal(t, []string{"menu Agents over terminal"}, in.key("cmd+1"))
	in.eventually("Agents is back with its session and the caret in the prompt", func() bool {
		s := in.snapshot()
		return in.selected("dock#agents") && s.main().screen() == "agents:session/"+session && focusedSession(s.key()) == session
	})
	in.key("cmd+3")
	in.eventually("Terminals is back with its terminal and the keys", func() bool {
		return in.shows("terminals:"+made.ID) && in.terminalHasKeys(made.Session)
	})
}

func TestAScreenGivesTheKeysBackWhereTheyWere(t *testing.T) {
	in := start(t, "macui-screens-keys-back", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	session := in.sessionIn("worktree=" + side)
	in.openNvim(side)
	settled := func(what string, holds func(s snapshot) bool) {
		in.eventually(what, func() bool { return holds(in.snapshot()) })
		testutil.Never(t, func() bool { return !holds(in.snapshot()) }, testutil.Timeout(time.Second))
	}
	inChat := func(s snapshot) bool {
		return s.main().screen() == "editor-nvim:"+side && s.main().columnHasKeys() && focusedSession(s.key()) == session
	}
	inTree := func(screen string) func(s snapshot) bool {
		return func(s snapshot) bool {
			w := s.main()
			return w.screen() == screen && w.surface() != nil && !w.mainHasKeys() && !w.columnHasKeys() && s.key() != nil && s.key().Responder != "TerminalSurfaceView"
		}
	}
	in.pointer("click", session+"/composer/0")
	in.eventually("the chat has the keys", func() bool { return inChat(in.snapshot()) })
	in.key("cmd+4", "cmd+2")
	settled("the chat has the keys again", inChat)

	in.key("opt+cmd+left", "opt+cmd+left")
	in.eventually("the nvim list has the keys", func() bool { return inTree("editor-nvim:" + side)(in.snapshot()) })
	in.key("cmd+4", "cmd+2")
	settled("the nvim list has the keys again", inTree("editor-nvim:"+side))

	in.key("opt+cmd+t")
	made := in.terminalAdded(nil)
	in.eventually("the terminal has the keys", func() bool { return in.terminalHasKeys(made.Session) })
	in.key("opt+cmd+left", "cmd+4", "cmd+3")
	settled("the terminal list has the keys again", inTree("terminals:"+made.ID))
}

func TestCmdJGoesFromASessionToItsNvimAndBack(t *testing.T) {
	in := start(t, "macui-screens-cmd-j", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	session := in.sessionIn("worktree=" + side)
	in.key("h", "i")
	in.snapshotAt("1280x800")

	assert.Equal(t, []string{"menu Session and Its nvim"}, in.key("cmd+j"))

	in.eventually("the nvim of the session's worktree starts with the keys", in.nvimHasKeys(side))
	in.eventually("the session is in the chat beside it", func() bool {
		w := in.snapshot().main()
		return w.has("screen.column") && w.has(session+"/composer/0") && w.node("worktrees#"+side).Role == "row selected"
	})
	in.look("screens-neovim-1280", "1280x800")
	in.pointer("click", session+"/composer/0")
	in.key("return")
	in.eventually("the prompt sent from the chat has the text typed on Agents", func() bool {
		return in.snapshot().main().find(func(e element) bool { return strings.Contains(e.ID, "/msg/user/") && e.Label == "hi" }) != nil
	})
	in.openTag("screen.column/tag", "tag.sessions")
	in.look("screens-neovim-tag-1280", "")
	in.pointer("click", "screen.main")

	assert.Equal(t, []string{"menu Session and Its nvim over terminal"}, in.key("cmd+j"))

	in.eventually("the session is back on Agents with the caret in its prompt", func() bool {
		s := in.snapshot()
		return s.main().screen() == "agents:session/"+session && !s.main().has("screen.column") && focusedSession(s.key()) == session
	})
	in.look("screens-agents-1280", "1280x800")
	in.openTag("screen.main/tag", "tag.nvim")
	in.look("screens-agents-tag-1280", "")
	in.pointer("click", "tag.nvim")
	in.eventually("the nvim button of the open tag goes there too", in.nvimHasKeys(side))
}

func TestNvimListStartsAndSwitchesNvims(t *testing.T) {
	in := start(t, "macui-screens-two-nvims", "")
	one := in.worktree(in.repo, "one", "2026-11-03T10:00:00")
	two := in.worktree(in.repo, "two", "2026-11-03T11:00:00")

	in.pointer("click", "dock#editor-nvim")
	in.eventually("the list has both worktrees and no nvim starts", func() bool {
		w := in.snapshot().main()
		return w.has("worktrees#"+one) && w.has("worktrees#"+two) && w.screen() == "empty"
	})
	in.look("screens-neovim-empty-1280", "1280x800")
	surface := func(root string) string {
		in.pointer("click", "worktrees#"+root)
		in.eventually("the nvim of "+root+" has the keys", in.nvimHasKeys(root))
		return in.snapshot().main().surface().ID
	}
	first, second := surface(one), surface(two)

	assert.NotEqual(t, first, second)
	assert.Equal(t, first, surface(one), "the first nvim is the same one, not a new start")
	in.key("cmd+opt+left")
	in.eventually("the list has the keys at the nvim on screen", func() bool { return in.selected("worktrees#"+one) && !in.snapshot().main().mainHasKeys() })
	in.key("j")
	require.True(t, in.shows("editor-nvim:"+one), "j moves only the cursor")
	in.key("return")
	in.eventually("return picks the row", in.nvimHasKeys(two))
}

func TestReturnStartsAnNvimThatStopped(t *testing.T) {
	in := start(t, "macui-screens-idle", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	in.sessionIn("worktree=" + side)
	in.openNvim(side)
	in.stopNvims()
	in.eventually("the screen says nvim is not running", func() bool {
		w := in.snapshot().main()
		return w.screen() == "editor-nvim:"+side && w.has("pane.state/action") && w.surface() == nil
	})
	in.key("cmd+1", "cmd+2")
	in.eventually("the idle nvim has the keys", func() bool { return in.snapshot().main().mainHasKeys() })

	in.key("return")

	in.eventually("return starts it", in.nvimHasKeys(side))
}

func TestNeedsYouFromNeovimOpensInTheColumnOrOnAgents(t *testing.T) {
	in := start(t, "macui-screens-needs", permissionScript)
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	in.sessionIn("worktree=" + side)
	in.openNvim(side)
	same := in.waiting("worktree=" + side)
	require.True(t, in.shows("editor-nvim:"+side), "a session that starts to wait moves nothing")

	in.key("ctrl+cmd+j")

	in.eventually("the waiting session of this worktree shows in the column with the caret in its prompt", func() bool {
		s := in.snapshot()
		w := s.main()
		return w.screen() == "editor-nvim:"+side && w.columnHasKeys() && focusedSession(s.key()) == same
	})
	in.look("screens-neovim-needs-1280", "1280x800")
	next := in.waiting("worktree=" + side)
	in.cm("ui", "present", "inbox")
	var pin string
	in.eventually("the next session's request is pinned in the inbox", func() bool {
		p := in.snapshot().kind("popover")
		if p == nil {
			return false
		}
		e := p.find(func(e element) bool { return strings.HasPrefix(e.ID, "inbox.pinned#"+next+"/") })
		if e != nil {
			pin = e.ID
		}
		return e != nil
	})
	in.pointer("click", pin)
	in.eventually("the notification opens it in the column too", func() bool {
		s := in.snapshot()
		return s.main().screen() == "editor-nvim:"+side && s.main().columnHasKeys() && focusedSession(s.key()) == next
	})
	other := in.waiting()
	in.eventually("the status line counts all", func() bool {
		n := in.snapshot().main().node("statusbar.needs")
		return n != nil && n.Label == "3 need you"
	})
	in.pointer("click", "statusbar.needs")
	row := "needs.list#mirror:" + other
	in.eventually("the list has the session of the other worktree", func() bool {
		p := in.snapshot().kind("popover")
		return p != nil && p.has(row)
	})
	in.pointer("click", row)

	in.eventually("it shows on Agents with the caret in its prompt", func() bool {
		s := in.snapshot()
		return s.main().screen() == "agents:session/"+other && focusedSession(s.key()) == other
	})
}

func TestCmdNFromNeovimOpensOnAgents(t *testing.T) {
	in := start(t, "macui-screens-cmd-n", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	in.sessionIn("worktree=" + side)
	in.openNvim(side)
	before := in.sessions()

	in.key("cmd+n")

	added := in.added(before)
	assert.Equal(t, side, added.Worktree)
	in.eventually("the new session is on Agents with the caret in its prompt", func() bool {
		s := in.snapshot()
		return s.main().screen() == "agents:session/"+added.ID && focusedSession(s.key()) == added.ID
	})
}

func TestCmdWHidesTheChatAndNothingElse(t *testing.T) {
	in := start(t, "macui-screens-close", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	session := in.sessionIn("worktree=" + side)
	in.key("cmd+w")
	in.openNvim(side)
	in.eventually("the chat shows the session", func() bool { return in.snapshot().main().has(session + "/composer/0") })
	in.key("cmd+w")
	in.eventually("cmd+w over nvim keeps it", in.nvimHasKeys(side))

	in.pointer("click", session+"/composer/0")
	in.eventually("the chat has the keys", func() bool { return in.snapshot().main().columnHasKeys() })
	in.key("cmd+w")

	in.eventually("cmd+w in the chat hides it and nvim gets the keys", func() bool {
		return !in.snapshot().main().has("screen.column") && in.nvimHasKeys(side)()
	})
	in.key("cmd+b")
	in.eventually("cmd+b brings the chat back with the same session", func() bool {
		w := in.snapshot().main()
		return w.has("screen.column") && w.has(session+"/composer/0")
	})
}

func TestChatSlidesOverANarrowNvim(t *testing.T) {
	in := start(t, "macui-screens-narrow", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	session := in.sessionIn("worktree=" + side)
	in.openNvim(side)
	var width float64
	in.eventually("at 800 pt nvim has the whole width and the chat is away", func() bool {
		w := in.snapshotAt("800x800").main()
		s := w.surface()
		if s == nil || w.has("screen.column") {
			return false
		}
		width = s.Frame.Width
		return width > 700
	})

	in.key("cmd+b")

	in.eventually("the chat slides over nvim, with the keys, and nvim keeps its width", func() bool {
		s := in.snapshot()
		w := s.main()
		nvim, chat := w.surface(), w.node("screen.column")
		return nvim != nil && nvim.Frame.Width == width && chat != nil && chat.Frame.X+chat.Frame.Width <= 800 && w.columnHasKeys() && focusedSession(s.key()) == session
	})
	in.look("screens-neovim-sheet-800", "800x800")
	in.key("cmd+b")
	in.eventually("cmd+b puts it away and nvim has the keys", func() bool {
		return !in.snapshot().main().has("screen.column") && in.nvimHasKeys(side)()
	})
}

func TestHeldCommandShowsDockDigits(t *testing.T) {
	in := start(t, "macui-screens-key-hints", "")

	in.key("hold:cmd")
	in.eventually("⌘ held shows a digit on each dock slot", func() bool {
		hints := in.snapshot().main().hints()
		return len(hints) > 2 && slices.Equal(hints[:3], []string{"1", "2", "3"})
	})
	in.key("release")
	in.eventually("the release hides the digits", func() bool { return len(in.snapshot().main().hints()) == 0 })
}

func TestAnAgentsCommandMovesNothing(t *testing.T) {
	in := start(t, "macui-screens-agent", "")
	shown := in.sessionIn()
	in.newSession()

	in.cm("command", "run", "agents.jump", "n=2")
	in.cm("command", "run", "agents.step", "by=1")
	in.sessions()

	assert.True(t, in.shows("agents:session/"+shown))
}

func TestHandoffSuccessorTakesThePlaceAndADeletedSessionLeavesIt(t *testing.T) {
	in := start(t, "macui-screens-successor", `{"closeSleep": 500}`)
	old := in.sessionIn()
	var handed struct {
		Session string `json:"session"`
	}
	in.json(&handed, "command", "run", "agents.handoff", "session="+old)
	require.NotEmpty(t, handed.Session)

	in.eventually("the successor takes the place of the old session", func() bool { return in.shows("agents:session/" + handed.Session) })

	in.cm("command", "run", "agents.delete", "session="+handed.Session)
	in.eventually("the deleted session is not on screen", func() bool { return !in.shows("agents:session/" + handed.Session) })
}

func TestGfOpensTheNeovimScreen(t *testing.T) {
	in := start(t, "macui-screens-gf", transcriptKeysScript)
	in.focusPlugin("agents", "agents.sidebar")
	sid := in.idleSession("Edit")
	edit := sid + "/tool/e1"
	in.pointer("click", sid+"/composer/0")
	in.focusIn(sid)
	in.stepOut("opt+cmd+up")
	in.mode("READ")
	in.key("g", "g", "j", "l", "j", "j")
	in.eventually("the bar is on the edit", in.barOn(edit))

	in.key("g", "f")

	in.eventually("the nvim of the session's worktree has the keys on its own screen", in.nvimHasKeys(in.repo))
}

func TestAsideShowsBesideItsSessionAndCmdWHidesIt(t *testing.T) {
	in := start(t, "macui-screens-aside", asideScript)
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

	in.eventually("the aside shows in the column at the right of its session", func() bool {
		w := in.snapshot().main()
		main, column := w.node("screen.main"), w.node("screen.column")
		return column != nil && column.Label == "agents.aside" && column.Frame.X > main.Frame.X+main.Frame.Width && w.has(aside+"/composer/0")
	})
	in.look("screens-aside-1280", "1280x800")
	in.pointer("click", aside+"/composer/0")
	in.focusIn(aside)
	in.key("cmd+w")

	in.eventually("cmd+w hides the aside and the session stays", func() bool {
		w := in.snapshot().main()
		return !w.has("screen.column") && w.has(card+"/submit") && w.screen() == "agents:session/"+spawned.Session
	})
}

func TestWikiEditOpensTheNeovimScreen(t *testing.T) {
	in := start(t, "macui-screens-wiki-edit", "")
	args, err := json.Marshal(map[string]string{"page": "a.md", "content": "# A\n\nBody.\n", "summary": "seed"})
	require.NoError(t, err)
	in.cm("command", "run", "wiki.write", "--args", string(args))
	in.showWikiPage("a.md")
	in.eventually("the page shows with Edit", func() bool { return in.snapshot().main().label("button", "Edit") != nil })

	in.pointer("click", "edit")

	in.eventually("the Neovim screen is in front with the keys in nvim", func() bool {
		s := in.snapshot()
		w := s.main()
		return strings.HasPrefix(w.screen(), "editor-nvim:") && w.mainHasKeys() && w.surface() != nil && s.key().Responder == "TerminalSurfaceView"
	})
}
