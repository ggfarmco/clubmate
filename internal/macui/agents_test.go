package macui_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestSectionMenuNew(t *testing.T) {
	app := start(t, "macui-new", "")
	for _, tc := range []struct{ section, title string }{
		{"triggers", "New trigger"},
		{"cron", "New cron job"},
	} {
		t.Run(tc.section, func(t *testing.T) {
			in := app.at(t)
			in.focusPlugin(tc.section, tc.section+".sidebar")
			before := in.sessions()
			assert.Equal(t, []string{"menu New"}, in.key("cmd+n"))
			added := in.added(before)
			in.eventually("the session is titled "+tc.title, func() bool {
				for _, s := range in.sessions() {
					if s.ID == added.ID {
						return s.Title == tc.title
					}
				}
				return false
			})
		})
	}
}

func TestAgentsMenuKeys(t *testing.T) {
	app := start(t, "macui-agents", "")
	app.focusPlugin("agents", "agents.sidebar")

	t.Run("cmd+n from the sessions tree", func(t *testing.T) {
		in := app.at(t)
		before := in.sessions()
		assert.Equal(t, []string{"menu New"}, in.key("cmd+n"))
		in.focusIn(in.added(before).ID)
	})
	t.Run("cmd+n opens a new tab and closing it deletes the session while it has no prompt", func(t *testing.T) {
		in := app.at(t)
		tabs := len(in.snapshot().main().tabs())
		before := in.sessions()
		in.key("cmd+n")
		added := in.added(before).ID
		in.focusIn(added)
		in.eventually("the session has a tab of its own", func() bool { return len(in.snapshot().main().tabs()) == tabs+1 })
		assert.Equal(t, []string{"menu Close Tab"}, in.key("cmd+shift+w"))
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
	t.Run("the sidebar + opens the session in a new tab too", func(t *testing.T) {
		in := app.at(t)
		tabs := len(in.snapshot().main().tabs())
		before := in.sessions()
		in.pointer("click", "new")
		in.focusIn(in.added(before).ID)
		in.eventually("the session has a tab of its own", func() bool { return len(in.snapshot().main().tabs()) == tabs+1 })
	})
}

func TestCloseSessionAsksWhileTheTurnRuns(t *testing.T) {
	release := filepath.Join(root, "build", "mac-ui", "macui-close-busy-release")
	require.NoError(t, os.RemoveAll(release))
	in := start(t, "macui-close-busy", fmt.Sprintf(`{"prompt": [{"match": "Hold", "wait": %q}]}`, release))
	in.focusPlugin("agents", "agents.sidebar")
	before := in.sessions()
	in.cm("command", "run", "agents.new", "prompt=Hold")
	id := in.added(before).ID
	in.focusIn(id)
	statusOf := func() string {
		list := in.sessions()
		if i := slices.IndexFunc(list, func(s session) bool { return s.ID == id }); i >= 0 {
			return list[i].Status
		}
		return ""
	}
	status := func(want string) func() bool { return func() bool { return statusOf() == want } }
	in.eventually("the turn runs", status("running"))

	assert.Equal(t, []string{"menu Close Session"}, in.key("cmd+opt+delete"))
	in.eventually("the close alert is the key window", func() bool { return in.alert() != nil })
	assert.Equal(t, []string{"alert"}, in.key("esc"))
	in.eventually("esc keeps the session", func() bool { return in.alert() == nil })
	assert.Equal(t, []string{"menu Close Terminal"}, in.key("cmd+w"))
	in.eventually("cmd+w hides the session's part only", func() bool { return in.snapshot().main().has("part.empty") })
	testutil.Never(t, func() bool { return statusOf() != "running" }, testutil.Timeout(time.Second))

	in.cm("ui", "menu", "sessions#"+id, "Close Session", "--context")
	in.eventually("the row menu's close alert is the key window", func() bool { return in.alert() != nil })
	assert.Equal(t, []string{"alert"}, in.key("esc"))
	in.eventually("esc keeps the session", func() bool { return in.alert() == nil })
	testutil.Never(t, func() bool { return statusOf() != "running" }, testutil.Timeout(time.Second))

	require.NoError(t, os.WriteFile(release, nil, 0o600))
	in.eventually("the turn ends", status("done"))
	in.pointer("click", "sessions#"+id)
	in.eventually("the row shows the session again", func() bool { return in.snapshot().main().has(id + "/composer/0") })
	in.pointer("click", id+"/composer/0")
	in.focusIn(id)
	in.key("cmd+opt+delete")
	in.eventually("an idle session closes without asking", status("closed"))
}

func TestCloseSessionAsksWhileATerminalRunsAProcess(t *testing.T) {
	in := start(t, "macui-close-terminal", "")
	in.focusPlugin("terminals", "terminals.sidebar")
	ids := func() []string {
		var list []struct {
			ID          string `json:"id"`
			Owner       string `json:"owner"`
			WorkspaceID string `json:"workspaceId"`
		}
		in.json(&list, "session", "list")
		var out []string
		for _, s := range list {
			if s.Owner == "terminals" && s.WorkspaceID == in.workspace {
				out = append(out, s.ID)
			}
		}
		return out
	}
	before := ids()
	in.cm("command", "run", "terminals.new")
	var id string
	in.eventually("a terminal is added", func() bool {
		for _, s := range ids() {
			if !slices.Contains(before, s) {
				id = s
				return true
			}
		}
		return false
	})
	in.cm("session", "send", id, "sleep 600", "--enter")
	in.eventually("the terminal is busy", func() bool {
		var busy struct {
			Busy bool `json:"busy"`
		}
		in.json(&busy, "command", "run", "terminals.busy", "sessionId="+id)
		return busy.Busy
	})

	assert.Equal(t, []string{"menu Close Session over terminal"}, in.key("cmd+opt+delete"))
	in.eventually("the close alert is the key window", func() bool { return in.alert() != nil })
	assert.Equal(t, []string{"alert"}, in.key("esc"))
	in.eventually("esc keeps the terminal", func() bool { return in.alert() == nil })
	testutil.Never(t, func() bool { return !slices.Contains(ids(), id) }, testutil.Timeout(time.Second))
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
	in.mode("TREE")
	in.key("return")
	in.focusIn(parent)
	testutil.Never(t, func() bool { return in.snapshot().main().has(kid) }, testutil.Timeout(time.Second))

	in.stepOut("opt+cmd+left")
	in.mode("TREE")
	in.key("l")
	in.eventually("the child row shows under its parent", func() bool { return in.snapshot().main().has(kid) })
	in.pointer("click", kid)
	in.mode("TREE")
	in.key("return")
	in.focusIn(child)
}
