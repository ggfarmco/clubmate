package macui_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

type terminalInstance struct {
	ID      string `json:"id"`
	Session string `json:"session"`
	Root    string `json:"root"`
	Exited  bool   `json:"exited"`
}

func (in *instance) terminalList() []terminalInstance {
	in.t.Helper()
	var list []terminalInstance
	in.json(&list, "command", "run", "terminals.instances")
	return list
}

func (in *instance) terminalAdded(before []terminalInstance) terminalInstance {
	in.t.Helper()
	var added terminalInstance
	in.eventually("a terminal is added", func() bool {
		for _, t := range in.terminalList() {
			known := false
			for _, b := range before {
				known = known || b.ID == t.ID
			}
			if !known {
				added = t
				return true
			}
		}
		return false
	})
	return added
}

func (in *instance) terminalHasKeys(session string) bool {
	in.t.Helper()
	s := in.snapshot()
	w := s.key()
	return w != nil && w.Responder == "TerminalSurfaceView" && s.main().has("terminal-"+session)
}

func (in *instance) sessionIn(args ...string) string {
	in.t.Helper()
	in.focusPlugin("agents", "agents.sidebar")
	before := in.sessions()
	in.cm(append([]string{"command", "run", "agents.new"}, args...)...)
	id := in.added(before).ID
	in.focusIn(id)
	return id
}

func TestOptCmdTGoesToTerminalsAndBack(t *testing.T) {
	in := start(t, "macui-terminal-toggle", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	session := in.sessionIn("worktree=" + side)

	assert.Equal(t, []string{"menu Terminal"}, in.key("opt+cmd+t"))

	made := in.terminalAdded(nil)
	assert.Equal(t, side, made.Root)
	in.eventually("the worktree's terminal has the keys on Terminals", func() bool {
		return in.shows("terminals:"+made.ID) && in.terminalHasKeys(made.Session)
	})
	in.look("screens-terminals-1280", "1280x800")
	in.key("opt+cmd+t")
	in.eventually("again goes back to the session with the caret in its prompt", func() bool {
		s := in.snapshot()
		return s.main().screen() == "agents:session/"+session && focusedSession(s.key()) == session
	})
	in.key("opt+cmd+t")
	in.eventually("the same terminal is back", func() bool { return in.shows("terminals:"+made.ID) && in.terminalHasKeys(made.Session) })

	assert.Len(t, in.terminalList(), 1)
}

func TestShiftOptCmdTStartsSecond(t *testing.T) {
	in := start(t, "macui-terminal-second", "")
	in.sessionIn()
	in.key("opt+cmd+t")
	first := in.terminalAdded(nil)
	in.eventually("the first terminal has the keys", func() bool { return in.terminalHasKeys(first.Session) })

	assert.Equal(t, []string{"menu New Terminal in Worktree over terminal"}, in.key("shift+opt+cmd+t"))

	second := in.terminalAdded([]terminalInstance{first})
	in.eventually("the second has the keys", func() bool { return in.shows("terminals:"+second.ID) && in.terminalHasKeys(second.Session) })
	in.eventually("its shell waits for a command", func() bool {
		var busy struct {
			Busy bool `json:"busy"`
		}
		in.json(&busy, "command", "run", "terminals.busy", "sessionId="+second.Session)
		return !busy.Busy && strings.TrimSpace(in.cm("session", "read", second.Session)) != ""
	})
	in.key("cmd+w")
	in.eventually("cmd+w closes the terminal with the keys and the first one stays", func() bool {
		list := in.terminalList()
		return len(list) == 1 && list[0].ID == first.ID && !in.shows("terminals:"+second.ID)
	})
}

func TestExitedTerminalRestartsOnReturn(t *testing.T) {
	in := start(t, "macui-terminal-exit", "")
	in.sessionIn()
	in.key("opt+cmd+t")
	made := in.terminalAdded(nil)
	in.eventually("the terminal has the keys", func() bool { return in.terminalHasKeys(made.Session) })

	in.eventually("the shell shows a prompt", func() bool { return strings.TrimSpace(in.cm("session", "read", made.Session)) != "" })
	in.cm("session", "send", made.Session, "exit", "--enter")

	in.eventually("the pane stays and says exited", func() bool {
		return in.shows("terminals:"+made.ID) && in.snapshot().main().label("text", "exited") != nil
	})
	in.look("terminal-exited-1280", "1280x800")
	in.key("return")
	in.eventually("return restarts it in the same place", func() bool {
		list := in.terminalList()
		return len(list) == 1 && !list[0].Exited && list[0].ID == made.ID && in.shows("terminals:"+made.ID) && in.terminalHasKeys(list[0].Session)
	})
}

func TestTerminalsMarkOpensList(t *testing.T) {
	in := start(t, "macui-terminal-list", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	in.sessionIn("worktree=" + side)
	in.key("opt+cmd+t")
	made := in.terminalAdded(nil)
	mark := "wt:" + side + "/mark/terminals"
	in.eventually("the terminal has the keys", func() bool { return in.terminalHasKeys(made.Session) })
	in.key("opt+cmd+t")
	in.eventually("Agents is back and the row has the terminals mark", func() bool { return in.snapshot().main().has(mark) })

	in.pointer("click", mark)

	list := func() *window { return in.snapshot().kind("popover") }
	in.eventually("the terminal list opens with the keys", func() bool {
		w := list()
		return w != nil && w.Key && w.has("terminals.list#"+made.ID)
	})
	in.look("terminal-list-1280", "1280x800")
	in.key("m")
	in.eventually("m opens the row's menu", func() bool { return list().has("terminals.list#Show") })
	in.look("terminal-list-menu-1280", "1280x800")
	in.key("esc", "return")
	in.eventually("return shows it on Terminals with the keys", func() bool {
		return list() == nil && in.shows("terminals:"+made.ID) && in.terminalHasKeys(made.Session)
	})
}

func TestReturnRestartsExitedNvim(t *testing.T) {
	in := start(t, "macui-nvim-exit", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	in.sessionIn("worktree=" + side)
	in.key("cmd+j")
	surface := in.nvimHasKeys(side)
	in.eventually("nvim has the keys", surface)
	var nvims []struct {
		Session string `json:"session"`
	}
	in.json(&nvims, "command", "run", "editor-nvim.instances")
	require.Len(t, nvims, 1)

	in.cm("session", "kill", nvims[0].Session)

	in.eventually("the screen says nvim exited", func() bool { return in.snapshot().main().has("pane.state/action") })
	in.look("nvim-exited-1280", "1280x800")
	in.key("return")
	in.eventually("return restarts nvim", surface)
}

func TestEscInPaletteGivesKeysBackToNvim(t *testing.T) {
	in := start(t, "macui-nvim-palette", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	in.sessionIn("worktree=" + side)
	in.key("cmd+j")
	surface := in.nvimHasKeys(side)
	in.eventually("nvim has the keys", surface)

	in.key("cmd+k")
	in.eventually("the palette has the keys", func() bool { return !surface() })
	in.key("esc")

	in.eventually("nvim has the keys again", surface)
	testutil.Never(t, func() bool { return !surface() }, testutil.Timeout(time.Second))
}

func TestTerminalListRestartsAndClosesARow(t *testing.T) {
	in := start(t, "macui-terminal-list-actions", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	in.sessionIn("worktree=" + side)
	in.key("opt+cmd+t")
	made := in.terminalAdded(nil)
	mark := "wt:" + side + "/mark/terminals"
	in.eventually("the terminal has the keys", func() bool { return in.terminalHasKeys(made.Session) })
	in.key("opt+cmd+t")
	in.eventually("Agents is back and the row has the terminals mark", func() bool { return in.snapshot().main().has(mark) })
	open := func(action string) {
		in.pointer("click", mark)
		in.eventually("the list shows the row", func() bool { return in.snapshot().kind("popover").has("terminals.list#" + made.ID) })
		in.pointer("click", made.ID+"/"+action)
	}

	open("restart")

	in.eventually("the terminal runs on a new session in the same place", func() bool {
		list := in.terminalList()
		return len(list) == 1 && list[0].ID == made.ID && list[0].Session != made.Session && !list[0].Exited
	})
	open("close")
	in.eventually("the terminal is closed", func() bool { return len(in.terminalList()) == 0 })
}
