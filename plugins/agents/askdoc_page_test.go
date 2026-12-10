package main_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

func askPageOf(session, request string) string {
	return "ask:" + session + "/" + request
}

func askEventText(t *testing.T, event map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(event)
	require.NoError(t, err)
	return string(raw)
}

func (f *fixture) openAskPage(t *testing.T, workspace, session, request string) sdui.Node {
	t.Helper()
	page := askPageOf(session, request)
	f.h.Event(t, workspace, "agents.sidebar", session, "select", session)
	f.h.WaitSlot(t, workspace, "agents.main", shows(page+"/dock"))
	f.h.Event(t, workspace, "agents.main", page+"/bar", "askOpen", nil)
	return f.h.WaitSlot(t, workspace, "agents.main", shows(page))
}

func TestAskDocTranscriptCardBarAndChipOpenThePageAndBack(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)
	page := askPageOf(session, res.Request)
	f.h.Event(t, workspace, "agents.sidebar", session, "select", session)

	main := f.h.WaitSlot(t, workspace, "agents.main", shows(page+"/dock"))
	card := nodesWithID(main, page+"/entry")
	require.Len(t, card, 1)
	assert.Equal(t, "warning", card[0].Props["tone"])
	assert.Equal(t, "opt+q", nodesWithID(main, page+"/bar")[0].Props["shortcut"])
	assert.Nil(t, nodesWithID(main, page+"/card")[0].Props["shortcut"])
	assert.Equal(t, "Send answers", cardsOf(main, "composer")[0].Props["continue"])

	f.h.Event(t, workspace, "agents.main", page+"/bar", "askOpen", nil)
	main = f.h.WaitSlot(t, workspace, "agents.main", shows(page))
	assert.True(t, slices.ContainsFunc(main.Children, func(n sdui.Node) bool { return n.ID == page }))
	doc := nodesWithID(main, page)[0]
	assert.Equal(t, "document", doc.Type)
	assert.Equal(t, "ask", doc.Props["kind"])
	assert.Equal(t, "ask", doc.Props["action"])
	assert.Equal(t, "fill", doc.Props["size"])
	assert.Contains(t, doc.Props["ask"], `"state":"waiting"`)
	assert.Equal(t, "cmd+[", nodesWithID(main, "back")[0].Props["shortcut"])
	assert.Equal(t, "opt+q", nodesWithID(main, "askTranscript")[0].Props["shortcut"])
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool { return cardsOf(n, "tree")[0].Props["selected"] == session })

	f.h.Event(t, workspace, "agents.main", "askTranscript", "back", nil)
	f.h.WaitSlot(t, workspace, "agents.main", shows(page+"/dock"))
}

func TestAskDocPageEventsAnswerAndSendLeaveARecordWithThePrompt(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)
	page := askPageOf(session, res.Request)
	f.openAskPage(t, workspace, session, res.Request)

	for _, ev := range []map[string]any{
		{"op": "pick", "q": "approve", "value": "1"},
		{"op": "none", "q": "backport"},
		{"op": "text", "q": "release-note", "text": "Sync retries on 429."},
		{"op": "send"},
	} {
		f.h.Event(t, workspace, "agents.main", page, "ask", askEventText(t, ev))
	}

	assert.Equal(t, "answered", f.askRead(t, workspace, session, res.Request).State.State)
	f.h.Event(t, workspace, "agents.main", "back", "back", nil)
	main := f.h.WaitSlot(t, workspace, "agents.main", shows(page+"/prompt"))
	assert.Empty(t, nodesWithID(main, page+"/bar"))
	assert.Nil(t, cardsOf(main, "composer")[0].Props["continue"])
	prompt := cardsOf(nodesWithID(main, page+"/prompt")[0], "text")
	require.Len(t, prompt, 1)
	assert.True(t, strings.HasPrefix(prompt[0].Props["text"].(string), `[Clubmate] Answers to "PR #212 · Retry on 429"`))
	assert.Equal(t, "What Claude got", nodesWithID(main, page+"/prompt")[0].Props["label"])
}

func TestAskDocComposerSendWithOpenQuestionsMovesToTheFirstOpenOne(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)
	page := askPageOf(session, res.Request)
	f.h.Event(t, workspace, "agents.sidebar", session, "select", session)
	main := f.h.WaitSlot(t, workspace, "agents.main", shows(page+"/dock"))

	f.h.Event(t, workspace, "agents.main", cardsOf(main, "composer")[0].ID, "send", map[string]any{"text": ""})

	main = f.h.WaitSlot(t, workspace, "agents.main", shows(page))
	before := nodesWithID(main, page)[0].Props["ask"]
	f.h.Event(t, workspace, "agents.main", page, "ask", askEventText(t, map[string]any{"op": "pick", "q": "approve", "value": "1"}))

	main = f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		doc := nodesWithID(n, page)
		return len(doc) == 1 && doc[0].Props["ask"] != before
	})
	doc := nodesWithID(main, page)[0]
	assert.Equal(t, "b2", doc.Props["anchor"])
	assert.Greater(t, doc.Props["anchorRev"], float64(time.Now().Add(-time.Hour).UnixMilli()))
	assert.Equal(t, "waiting", f.askRead(t, workspace, session, res.Request).State.State)
}

func TestAskDocPageFileLinkOpensOnlyInsideTheWorktree(t *testing.T) {
	t.Parallel()
	f := start(t, asideScript(), testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json"), testutil.EchoPluginDirAs(t, codeManifest))
	workspace := f.workspace(t, newRepo(t))
	session := f.doneSession(t, workspace)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)
	page := askPageOf(session, res.Request)
	f.openAskPage(t, workspace, session, res.Request)
	inside := filepath.Join(f.session(t, workspace, session).Worktree, "ask.html")

	outside := map[string]any{"workspaceId": workspace, "slot": "agents.main", "nodeId": page, "action": "openFile", "value": filepath.Join(t.TempDir(), "outside.go")}
	require.ErrorContains(t, f.h.Client(t).Call(t.Context(), "ui.event", outside, nil), "outside the session's worktree")
	f.h.Event(t, workspace, "agents.main", page, "openFile", inside)

	assert.JSONEq(t, `{"path":"`+inside+`","focus":true}`, string(echoed(t, f, "editor-nvim.open")))
}

func TestAskDocAsideStaysBesideThePageWithOneBack(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)
	f.waitRecord(t, workspace, session, "canAside", func(r record) bool { return r.CanAside })
	page := askPageOf(session, res.Request)
	f.openAskPage(t, workspace, session, res.Request)

	f.h.Event(t, workspace, "agents.main", page, "ask", askEventText(t, map[string]any{"op": "aside", "q": "backport", "value": "2"}))

	aside := f.h.WaitSlot(t, workspace, "agents.aside", func(n sdui.Node) bool { return len(buttonsWith(n, "asideFull")) == 1 })
	assert.Empty(t, buttonsWith(aside, "asideParent"))
	main := f.h.WaitSlot(t, workspace, "agents.main", shows(page))
	assert.Len(t, cardsOf(main, "document"), 1)
}

func TestAskDocPageComesBackWhenTheUserReturnsToItsSessionUnlessLeftByBack(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	other := f.doneSession(t, workspace)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)
	page := askPageOf(session, res.Request)
	f.openAskPage(t, workspace, session, res.Request)
	away := func(n sdui.Node) bool { return !shows(page)(n) && !shows(page+"/dock")(n) }
	selectSession := func(id string) {
		f.h.Event(t, workspace, "agents.sidebar", id, "select", id)
	}

	selectSession(other)
	f.h.WaitSlot(t, workspace, "agents.main", away)
	selectSession(session)
	f.h.WaitSlot(t, workspace, "agents.main", shows(page))

	f.h.Event(t, workspace, "agents.main", "askTranscript", "back", nil)
	f.h.WaitSlot(t, workspace, "agents.main", shows(page+"/dock"))
	selectSession(other)
	f.h.WaitSlot(t, workspace, "agents.main", away)
	selectSession(session)
	f.h.WaitSlot(t, workspace, "agents.main", shows(page+"/dock"))

	f.h.Event(t, workspace, "agents.main", page+"/bar", "askOpen", nil)
	f.h.WaitSlot(t, workspace, "agents.main", shows(page))
	f.h.Event(t, workspace, "agents.main", page, "ask", askEventText(t, map[string]any{"op": "pick", "q": "approve", "value": "1"}))
	selectSession(other)
	f.h.WaitSlot(t, workspace, "agents.main", away)
	f.restartPlugin(t, workspace)
	selectSession(session)
	main := f.h.WaitSlot(t, workspace, "agents.main", shows(page))
	assert.Contains(t, nodesWithID(main, page)[0].Props["ask"], `"picked":true`)
}

func TestAskDocPageTakesTheFocusWhenOpenSessionReturnsToIt(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	other := f.doneSession(t, workspace)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)
	page := askPageOf(session, res.Request)
	f.openAskPage(t, workspace, session, res.Request)
	c := f.h.Client(t)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": workspace}, nil))
	f.views(t, workspace, "page/"+page, "page/"+page, "session/"+other)
	f.h.Event(t, workspace, "agents.sidebar", other, "select", other)
	for nextFocus(t, c, "agents", "agents.view/session/"+other) != other+"/composer" {
	}

	f.h.Event(t, workspace, "agents.view/session/"+session, session+"/open/session", "openSession", nil)

	f.h.WaitSlot(t, workspace, "agents.view/page/"+page, shows(page))
	assert.Empty(t, nextFocus(t, c, "agents", "agents.view/page/"+page))
}

func TestEventInViewSlotActsOnItsPage(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	other := f.doneSession(t, workspace)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)
	page := askPageOf(session, res.Request)
	f.openAskPage(t, workspace, session, res.Request)
	f.h.Event(t, workspace, "agents.sidebar", other, "select", other)
	f.views(t, workspace, "", "page/"+page, "session/"+other)
	f.h.WaitSlot(t, workspace, "agents.view/page/"+page, shows(page))

	f.h.Event(t, workspace, "agents.view/page/"+page, page, "ask", askEventText(t, map[string]any{"op": "pick", "q": "approve", "value": "1"}))

	f.h.WaitSlot(t, workspace, "agents.view/page/"+page, func(n sdui.Node) bool {
		nodes := nodesWithID(n, page)
		return len(nodes) > 0 && strings.Contains(fmt.Sprint(nodes[0].Props["ask"]), `"picked":true`)
	})
}

func TestSendAndTheSentBackOnAnAskPageInAViewFocusTheSession(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)
	page := askPageOf(session, res.Request)
	f.openAskPage(t, workspace, session, res.Request)
	c := f.h.Client(t)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": workspace}, nil))
	f.views(t, workspace, "page/"+page, "page/"+page)
	f.h.WaitSlot(t, workspace, "agents.view/page/"+page, shows(page))
	slot := "agents.view/page/" + page
	for _, ev := range []map[string]any{
		{"op": "pick", "q": "approve", "value": "1"},
		{"op": "none", "q": "backport"},
		{"op": "text", "q": "release-note", "text": "Sync retries on 429."},
	} {
		f.h.Event(t, workspace, slot, page, "ask", askEventText(t, ev))
	}

	f.h.Event(t, workspace, slot, page, "ask", askEventText(t, map[string]any{"op": "send"}))
	waitFocus(t, c, "agents", "agents.view/session/"+session, session+"/composer")

	f.h.Event(t, workspace, slot, page, "ask", askEventText(t, map[string]any{"op": "back"}))
	waitFocus(t, c, "agents", "agents.view/session/"+session, session+"/composer")
}

func TestBackOnAnAskPageInAViewFocusesItsSession(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	other := f.doneSession(t, workspace)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)
	page := askPageOf(session, res.Request)
	f.openAskPage(t, workspace, session, res.Request)
	c := f.h.Client(t)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": workspace}, nil))
	f.views(t, workspace, "page/"+page, "page/"+page)
	f.h.WaitSlot(t, workspace, "agents.view/page/"+page, shows(page))
	f.h.Event(t, workspace, "agents.sidebar", other, "select", other)
	for nextFocus(t, c, "agents", "agents.view/session/"+other) != other+"/composer" {
	}
	f.restartPlugin(t, workspace)
	f.h.WaitSlot(t, workspace, "agents.view/page/"+page, shows(page))
	c, err = rpc.Dial(t.Context(), f.h.Dirs.CoreSocket())
	require.NoError(t, err)
	defer c.Close()
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": workspace}, nil))

	f.h.Event(t, workspace, "agents.view/page/"+page, "back", "back", nil)

	waitFocus(t, c, "agents", "agents.view/session/"+session, session+"/composer")
}
