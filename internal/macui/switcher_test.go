package macui_test

import (
	"testing"
)

func TestSwitcherClosesOnEscapeOverAFocusedComposer(t *testing.T) {
	in := start(t, "macui-switcher-escape", "")
	in.focusPlugin("agents", "agents.sidebar")
	session := in.idleSession("Hello")
	in.pointer("click", session+"/composer/0")
	in.focusIn(session)

	in.key("ctrl+cmd+w")
	in.eventually("the switcher opens", func() bool {
		return in.snapshot().main().has("switcher#open")
	})
	in.key("esc")
	in.eventually("escape closes the switcher", func() bool {
		return !in.snapshot().main().has("switcher#open")
	})
}
