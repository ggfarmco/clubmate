package macui_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const captureKey = "cmd+opt+n"

func (in *instance) liveBoard(title string) string {
	in.t.Helper()
	var board struct {
		ID string `json:"id"`
	}
	in.json(&board, "command", "run", "factory.board-new", "template=blank", "title="+title, "repo="+in.repo)
	in.cm("command", "run", "factory.board-write", "board="+board.ID,
		`steps=[{"id":"read","title":"Read","role":"reader","column":"backlog","kind":"review"},{"id":"done","title":"Done","column":"done","kind":"review"}]`,
		`moves=[{"from":"read","to":"done"}]`,
		`roles=[{"id":"reader","title":"Reader","filler":"user:local"}]`)
	in.cm("command", "run", "factory.board-on", "board="+board.ID)
	return board.ID
}

func (in *instance) capturing() bool {
	in.t.Helper()
	w := in.snapshot().key()
	return w != nil && w.Responder == "CaptureTextView" && w.has("capture.text")
}

func (in *instance) write(text string) {
	in.t.Helper()
	keys := make([]string, 0, len(text))
	for _, r := range text {
		switch r {
		case ' ':
			keys = append(keys, "space")
		case '?':
			keys = append(keys, "shift+/")
		default:
			keys = append(keys, string(r))
		}
	}
	in.key(keys...)
	in.eventually("the field shows "+text, func() bool {
		return in.snapshot().main().has("capture.text") && in.snapshot().main().node("capture.text").Label == text
	})
}

func (in *instance) proposed(kind string) func() bool {
	return func() bool {
		row := in.snapshot().main().node("capture#" + kind)
		return row != nil && strings.Contains(row.Role, "selected")
	}
}

func TestCaptureOpensOverEveryScreenAndGivesTheKeysBack(t *testing.T) {
	in := start(t, "macui-capture-key", "")
	session := in.sessionIn()
	closed := func() bool { return !in.snapshot().main().has("capture.text") }

	for _, key := range []string{captureKey, "ru:" + captureKey} {
		in.focusIn(session)
		in.post(key)
		in.eventually(key+" opens the field over a prompt", in.capturing)
		in.post(key)
		in.eventually(key+" closes the field from inside", closed)
		in.eventually("the prompt has the keys again", func() bool { return focusedSession(in.snapshot().key()) == session })
	}
	for _, plugin := range []string{"backlog", "factory"} {
		in.focusPlugin(plugin, plugin+".sidebar")
		in.post(captureKey)
		in.eventually("the field opens over "+plugin, in.capturing)
		in.key("esc")
		in.eventually("esc closes it", closed)
	}

	in.key("opt+cmd+t")
	made := in.terminalAdded(nil)
	in.openOver(func() bool { return in.terminalHasKeys(made.Session) }, "ru:"+captureKey)
	in.focusPlugin("agents", "agents.sidebar")
	in.key("cmd+j")
	in.openOver(in.nvimHasKeys(in.repo), captureKey)
	in.key("cmd+j")
	in.eventually("Agents is back with the caret in the prompt", func() bool { return focusedSession(in.snapshot().key()) == session })

	in.key("cmd+k")
	in.eventually("the palette has the keys", func() bool { return focusedSession(in.snapshot().key()) == "" })
	in.post(captureKey)
	in.eventually("the field takes the palette's place", in.capturing)
	in.key("esc")
	in.eventually("the keys go to the prompt, not to the closed palette", func() bool { return focusedSession(in.snapshot().key()) == session })
}

func (in *instance) openOver(had func() bool, key string) {
	in.t.Helper()
	in.eventually("the surface has the keys", had)
	in.post(key)
	in.eventually("the field opens over the surface", in.capturing)
	in.key("esc")
	in.eventually("the surface has the keys again", had)
}

func TestReboundCaptureKeyWorksOnARussianLayout(t *testing.T) {
	in := start(t, "macui-capture-rebound", "", "-shortcutOverrides", `{"app.capture"=("cmd+opt+u");}`)
	in.sessionIn()

	in.post("ru:" + captureKey)
	in.post("ru:cmd+opt+u")

	in.eventually("the new key opens the field, the old one did not", in.capturing)
}

func TestCaptureSendsEachThoughtWhereItSays(t *testing.T) {
	in := start(t, "macui-capture-send", "")
	board := in.liveBoard("Desk")
	session := in.sessionIn()
	in.post(captureKey)
	in.eventually("the field is open", in.capturing)
	in.eventually("the card row says where it goes", func() bool {
		row := in.snapshot().main().node("capture#card")
		return row != nil && strings.HasSuffix(row.Label, "on Desk · waits for you")
	})

	in.write("rename the label")
	in.eventually("a plain thought is a card", in.proposed("card"))
	in.key("return")
	in.eventually("the card is in the list", in.sent("rename the label · Card"))
	var cards []struct {
		Title string `json:"title"`
		Board string `json:"board"`
	}
	in.json(&cards, "command", "run", "factory.cards")
	require.Len(t, cards, 1)
	assert.Equal(t, "rename the label", cards[0].Title)
	assert.Equal(t, board, cards[0].Board)

	in.write("why is it slow?")
	in.eventually("a question is a session", in.proposed("session"))
	in.key("shift+tab")
	in.eventually("shift+tab picks the task", in.proposed("task"))
	in.key("return")
	in.eventually("the task is in the list", in.sent("#1 why is it slow? · Task"))

	before := in.sessions()
	in.write("how does it work?")
	in.eventually("a question is a session again", in.proposed("session"))
	in.key("return")
	started := in.added(before)
	in.eventually("the session is in the list", in.sent("how does it work? · Session"))
	assert.True(t, in.capturing())
	assert.Equal(t, "agents:session/"+session, in.snapshot().main().screen())

	in.key("down", "return")
	in.eventually("return on the newest row opens the session", func() bool {
		return in.snapshot().main().screen() == "agents:session/"+started.ID && !in.snapshot().main().has("capture.text")
	})
}

func TestCaptureKeepsTheThoughtAcrossARestartAndStartsItOnTheScreen(t *testing.T) {
	in := start(t, "macui-capture-keep", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	session := in.sessionIn("worktree=" + side)
	in.post(captureKey)
	in.eventually("the field is open", in.capturing)
	in.write("half a thought")
	in.eventually("the session row is there", func() bool { return in.snapshot().main().has("capture#session") })
	in.pointer("click", "capture#session")
	in.eventually("the session is picked", in.proposed("session"))
	in.key("esc")
	in.eventually("esc closes it", func() bool { return !in.snapshot().main().has("capture.text") })

	in.restart("CLUBMATE_TEST_START_HOLD=0")
	in.eventually("the session is on screen again", func() bool { return in.shows("agents:session/" + session) })
	before := in.sessions()

	in.post(captureKey, "return")

	assert.Equal(t, side, in.added(before).Worktree)
	in.eventually("the thought was sent as it was kept", in.sent("half a thought · Session"))
}

func (in *instance) sent(label string) func() bool {
	return func() bool {
		row := in.snapshot().main().node("capture#line.0")
		return row != nil && strings.HasSuffix(row.Label, label)
	}
}
