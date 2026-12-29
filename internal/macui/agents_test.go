package macui_test

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestAgentsMenuKeys(t *testing.T) {
	app := start(t, "macui-agents", "")
	app.focusPlugin("agents", "agents.sidebar")

	t.Run("cmd+n from the sessions tree", func(t *testing.T) {
		in := app.at(t)
		before := in.sessions()
		assert.Equal(t, []string{"menu New"}, in.key("cmd+n"))
		in.focusIn(in.added(before).ID)
	})
	t.Run("opt+cmd+delete deletes a session that has no prompt", func(t *testing.T) {
		in := app.at(t)
		before := in.sessions()
		in.key("cmd+n")
		added := in.added(before).ID
		in.focusIn(added)
		in.key("cmd+opt+delete")
		in.eventually("the unused session is deleted", func() bool {
			return !slices.ContainsFunc(in.sessions(), func(s session) bool { return s.ID == added })
		})
	})
	t.Run("cmd+n with the caret in another prompt", func(t *testing.T) {
		in := app.at(t)
		in.key("h", "i")
		before := in.sessions()
		in.key("cmd+n")
		in.focusIn(in.added(before).ID)
	})
	t.Run("cmd+n with Context open", func(t *testing.T) {
		in := app.at(t)
		routes := in.key("cmd+i")
		require.Len(t, routes, 1)
		assert.NotContains(t, routes[0], "responder")
		before := in.sessions()
		in.key("cmd+n")
		in.focusIn(in.added(before).ID)
	})
	t.Run("ctrl+cmd+down and up step sessions", func(t *testing.T) {
		in := app.at(t)
		first := focusedSession(in.snapshot().key())
		require.NotEmpty(t, first)
		assert.Equal(t, []string{"menu Next Session"}, in.key("ctrl+cmd+down"))
		in.eventually("another session's prompt has the caret", func() bool {
			next := focusedSession(in.snapshot().key())
			return next != "" && next != first
		})
		assert.Equal(t, []string{"menu Previous Session"}, in.key("ctrl+cmd+up"))
		in.focusIn(first)
	})
	t.Run("cmd+shift+i reaches its shifted menu item", func(t *testing.T) {
		in := app.at(t)
		assert.Equal(t, []string{"menu Notifications", "menu Notifications"}, in.key("cmd+shift+i", "cmd+shift+i"))
	})
	t.Run("cmd+n over a terminal starts a session", func(t *testing.T) {
		in := app.at(t)
		in.focusPlugin("terminals", "terminals.sidebar")
		in.cm("command", "run", "terminals.new")
		in.eventually("the terminal has the keys", func() bool {
			w := in.snapshot().key()
			return w != nil && w.Responder == "TerminalSurfaceView"
		})
		sessions := in.sessions()
		assert.Equal(t, []string{"menu New over terminal"}, in.key("cmd+n"))
		in.focusIn(in.added(sessions).ID)
	})
	t.Run("agents.new from Terminals moves nothing; its row shows the session with the caret in the prompt", func(t *testing.T) {
		in := app.at(t)
		before := in.sessions()
		in.cm("command", "run", "agents.new")
		added := in.added(before).ID
		in.focusPlugin("agents", "agents.sidebar")
		in.focusIn(added)
	})
	t.Run("the header + shows the new session too", func(t *testing.T) {
		in := app.at(t)
		before := in.sessions()
		in.pointer("click", "plus")
		in.focusIn(in.added(before).ID)
	})
}

func TestReturnOnASessionRowOpensItAndNeverUnfoldsIt(t *testing.T) {
	in := start(t, "macui-session-return", "")
	in.focusPlugin("agents", "agents.sidebar")
	parent := in.idleSession("Hello")
	before := in.sessions()
	in.runAs(parent, "command", "run", "--agent", "agents.new", "prompt=Hello", "kind=feature", "size=S")
	child := in.added(before).ID
	kid := "sessions#" + child

	in.pointer("click", "sessions#"+parent)
	in.focusIn(parent)
	in.stepOut("opt+cmd+left")
	in.mode("TREE")
	in.key("return")
	in.focusIn(parent)
	testutil.Never(t, func() bool { return in.snapshot().main().has(kid) }, testutil.Timeout(time.Second))

	in.stepOut("opt+cmd+left")
	in.mode("TREE")
	in.key("l")
	in.eventually("the child row shows under its parent", func() bool { return in.snapshot().main().has(kid) })
	in.key("j")
	in.key("return")
	in.focusIn(child)
}

func TestTimeReportFromSessionDock(t *testing.T) {
	in := start(t, "macui-times-dock", "")
	in.focusPlugin("agents", "agents.sidebar")
	session := in.idleSession("Paper")
	in.pointer("click", "sessions#"+session)
	in.focusIn(session)
	in.pointer("click", "sessions#times")
	in.eventually("time report", func() bool { return in.snapshot().main().has("times/days") })
	testutil.Never(t, func() bool { return in.snapshot().main().has("banner") }, testutil.Timeout(time.Second))
	in.pointer("click", "sessions#"+session)
	in.focusIn(session)
}
