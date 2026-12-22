package macui_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"clubmate/internal/testutil"
)

const timesScript = `{"resume": true, "prompt": [{"update": {"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "Read ` + "`notes.txt`" + `", "kind": "read", "status": "completed"}}, {"update": {"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": "Read it."}}}]}`

const userWindow = 2100 * time.Millisecond

func TestTimesKeysHaveOneOwner(t *testing.T) {
	in := start(t, "macui-times", timesScript)
	in.focusPlugin("agents", "agents.sidebar")
	session := in.idleSession("Go")
	in.pointer("click", "sessions#"+session)
	in.focusIn(session)
	page := "times:" + session
	menuKey := func(key string) {
		in.t.Helper()
		assert.Equal(in.t, []string{"monitor"}, in.key(key), key)
	}

	in.key("opt+cmd+i")
	in.eventually("the page of the session takes the place of the chat", func() bool { return in.shows("agents:page/" + page) })
	in.eventually("the turns have a menu", func() bool { return in.snapshot().main().has(page + "/turn.menu") })
	menuKey("t")
	in.key("cmd+[")
	in.eventually("cmd+[ goes back to the chat", func() bool { return in.shows("agents:session/" + session) })

	testutil.Never(t, func() bool { return !in.shows("agents:session/" + session) }, userWindow)
	in.key("cmd+k")
	in.eventually("the palette has the keys", func() bool { return in.snapshot().key().Responder == "NSTextView" })
	in.key("t", "i", "m", "e", "space", "a", "n", "d", "return")
	in.eventually("the command palette opens the page of the workspace", func() bool { return in.shows("agents:page/times") })
	in.pointer("click", "sessions#"+session)
	in.eventually("a click on the row goes back to the chat", func() bool { return in.shows("agents:session/" + session) })

	in.pointer("click", "sessions#times")
	in.eventually("the dock row opens the page of the workspace", func() bool { return in.shows("agents:page/times") })
	in.eventually("the days have a menu", func() bool { return in.snapshot().main().has("times/days.menu") })
	for _, key := range []string{"d", "a", "m"} {
		menuKey(key)
	}
	in.key("/")
	in.eventually("the search has the keys", func() bool {
		w := in.snapshot().key()
		return w != nil && strings.Contains(w.Responder, "Text")
	})
	assert.NotEqual(t, []string{"monitor"}, in.key("d"), "a field takes the letter")
}
