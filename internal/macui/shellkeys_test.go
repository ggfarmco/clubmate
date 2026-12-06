package macui_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCmdJRoutesFromTerminal(t *testing.T) {
	in := start(t, "macui-shell-cmd-j", "")
	in.cm("command", "run", "terminals.new")
	in.focusPlugin("terminals", "terminals.main")
	in.eventually("the terminal has the keys", func() bool {
		w := in.snapshot().key()
		return w != nil && w.Responder == "TerminalSurfaceView"
	})

	assert.Equal(t, []string{"menu Scratch Screen over terminal"}, in.key("cmd+j"))
}

func TestSessionKeysWorkWithBacklogPicked(t *testing.T) {
	in := start(t, "macui-shell-session-keys", "")
	in.focusPlugin("agents", "agents.sidebar")
	before := in.sessions()
	in.cm("command", "run", "agents.new")
	first := in.added(before)
	before = in.sessions()
	in.cm("command", "run", "agents.new")
	second := in.added(before)
	in.focusIn(second.ID)
	in.focusPlugin("backlog", "backlog.sidebar")

	assert.Equal(t, []string{"menu Next Session"}, in.key("ctrl+cmd+down"))

	in.focusIn(first.ID)
}
