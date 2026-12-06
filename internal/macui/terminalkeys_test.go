package macui_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

func TestOptCmdTTogglesWorktreeTerminal(t *testing.T) {
	in := start(t, "macui-terminal-toggle", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	session := in.sessionIn("worktree=" + side)

	assert.Equal(t, []string{"menu Terminal"}, in.key("opt+cmd+t"))

	made := in.terminalAdded(nil)
	assert.Equal(t, side, made.Root)
	in.eventually("the worktree's terminal has the keys in the split", func() bool {
		return in.splitHolds("terminal:"+made.ID) && in.terminalHasKeys(made.Session)
	})
	in.look("terminal-split-1280", "1280x800")
	in.key("opt+cmd+t")
	in.eventually("the split is gone", func() bool { return !in.snapshot().main().has("split") })
	in.focusIn(session)
	in.key("opt+cmd+t")
	in.eventually("the same terminal is back", func() bool { return in.splitHolds("terminal:"+made.ID) && in.terminalHasKeys(made.Session) })

	in.key("cmd+j")
	in.eventually("the scratch screen shows", func() bool { return in.snapshot().main().label("switch", "scratch") != nil })
	in.key("opt+cmd+t")
	in.eventually("the terminal takes the chat column beside the running nvim", func() bool {
		return in.snapshot().main().label("pane", "terminal:"+made.ID) != nil && in.snapshot().main().has("editor-nvim.main/surface") && in.terminalHasKeys(made.Session)
	})
	in.look("terminal-column-1280", "1280x800")
	in.key("opt+cmd+t")
	in.eventually("the chat is back", func() bool {
		w := in.snapshot().main()
		return !w.has("column.terminal") && w.hasPrefix(session+"/composer")
	})
	assert.Len(t, in.terminalList(), 1)
}

func TestShiftOptCmdTStartsSecond(t *testing.T) {
	in := start(t, "macui-terminal-second", "")
	session := in.sessionIn()
	in.key("opt+cmd+t")
	first := in.terminalAdded(nil)
	in.eventually("the first terminal has the keys", func() bool { return in.terminalHasKeys(first.Session) })

	assert.Equal(t, []string{"menu New Terminal in Worktree over terminal"}, in.key("shift+opt+cmd+t"))

	second := in.terminalAdded([]terminalInstance{first})
	in.eventually("the second takes the split", func() bool { return in.splitHolds("terminal:"+second.ID) && in.terminalHasKeys(second.Session) })
	in.key("opt+cmd+t")
	in.eventually("the split is gone", func() bool { return !in.snapshot().main().has("split") })
	in.focusIn(session)
	in.key("opt+cmd+t")
	in.eventually("the one used last is shown", func() bool { return in.splitHolds("terminal:"+second.ID) && in.terminalHasKeys(second.Session) })
	in.key("cmd+opt+delete")
	in.eventually("the terminal with the keys is closed", func() bool {
		return len(in.terminalList()) == 1 && !in.snapshot().main().has("split")
	})
	in.focusIn(session)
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
		return in.splitHolds("terminal:"+made.ID) && in.snapshot().main().label("text", "exited") != nil
	})
	in.look("terminal-exited-1280", "1280x800")
	in.key("return")
	in.eventually("return restarts it in the same place", func() bool {
		list := in.terminalList()
		return len(list) == 1 && !list[0].Exited && list[0].ID == made.ID && in.splitHolds("terminal:"+made.ID) && in.terminalHasKeys(list[0].Session)
	})
}

func TestTerminalsMarkOpensList(t *testing.T) {
	in := start(t, "macui-terminal-list", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	in.sessionIn("worktree=" + side)
	in.key("opt+cmd+t")
	made := in.terminalAdded(nil)
	mark := "wt:" + side + "/mark/terminals"
	in.eventually("the row has the terminals mark", func() bool { return in.snapshot().main().has(mark) })
	in.key("opt+cmd+t")
	in.eventually("the split is gone", func() bool { return !in.snapshot().main().has("split") })

	in.pointer("click", mark)

	list := func() *window { return in.snapshot().kind("popover") }
	in.eventually("the terminal list opens with the keys", func() bool {
		w := list()
		return w != nil && w.Key && w.has("terminals.list#"+made.ID)
	})
	in.look("terminal-list-1280", "1280x800")
	in.key("m")
	in.eventually("m opens the row's menu", func() bool { return list().has("terminals.list#Put into the split") })
	in.look("terminal-list-menu-1280", "1280x800")
	in.key("esc", "return")
	in.eventually("return shows it in the split with the keys", func() bool {
		return list() == nil && in.splitHolds("terminal:"+made.ID) && in.terminalHasKeys(made.Session)
	})
}

func TestReturnRestartsExitedNvim(t *testing.T) {
	in := start(t, "macui-scratch-nvim-exit", "")
	session := in.sessionIn()
	in.key("cmd+j")
	surface := func() bool {
		w := in.snapshot()
		return w.main().has("editor-nvim.main/surface") && w.key().Responder == "TerminalSurfaceView"
	}
	in.eventually("nvim has the keys", surface)
	var nvims []struct {
		Session string `json:"session"`
	}
	in.json(&nvims, "command", "run", "editor-nvim.instances")
	require.Len(t, nvims, 1)

	in.cm("session", "kill", nvims[0].Session)

	in.eventually("the pane says nvim exited", func() bool { return in.snapshot().main().has("pane.state/action") })
	in.look("nvim-exited-1280", "1280x800")
	in.key("return")
	in.eventually("return restarts nvim", surface)
	in.key("cmd+b")
	in.eventually("the chat column has the keys", func() bool { return focusedSession(in.snapshot().key()) == session })
	in.key("cmd+j")
	in.eventually("cmd+j gives the session's page back", func() bool {
		w := in.snapshot().main()
		return w.label("switch", "main") != nil && w.has(session+"/composer/0")
	})
}

func TestTerminalListRestartsAndClosesARow(t *testing.T) {
	in := start(t, "macui-terminal-list-actions", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	in.sessionIn("worktree=" + side)
	in.key("opt+cmd+t")
	made := in.terminalAdded(nil)
	mark := "wt:" + side + "/mark/terminals"
	in.eventually("the row has the terminals mark", func() bool { return in.snapshot().main().has(mark) })
	in.key("opt+cmd+t")
	in.eventually("the split is gone", func() bool { return !in.snapshot().main().has("split") })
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
