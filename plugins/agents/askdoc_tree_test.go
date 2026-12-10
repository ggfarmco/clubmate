package main_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

func treeSays(text string) func(sdui.Node) bool {
	return func(n sdui.Node) bool {
		raw, err := json.Marshal(n)
		return err == nil && strings.Contains(string(raw), text)
	}
}

func headerSays(text string) func(sdui.Node) bool {
	return func(n sdui.Node) bool { return slices.ContainsFunc(cardsOf(n, "header"), treeSays(text)) }
}

func both(first, second func(sdui.Node) bool) func(sdui.Node) bool {
	return func(n sdui.Node) bool { return first(n) && second(n) }
}

func TestAskDocHeldAndUndoneTreesAreValidAndSayTheHold(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAskEnv(t, askLongHold)
	request := f.askAnswerAll(t, workspace, session)
	page := askPageOf(session, request)
	f.openAskPage(t, workspace, session, request)

	f.h.Event(t, workspace, "agents.main", page, "ask", askEventText(t, map[string]any{"op": "send"}))

	held := f.h.WaitSlot(t, workspace, "agents.main", both(shows(page+"/dock"), headerSays(`"Sending in 3`)))
	require.NoError(t, internalsdui.Validate(held))
	assert.Equal(t, "play.circle", cardsOf(held, "header")[0].Props["icon"])
	assert.Equal(t, "Sending in %d s", f.session(t, workspace, session).AskHeaderWord)
	f.h.WaitSlot(t, workspace, "agents.sidebar", treeSays(`"detail":"sending 3`))
	f.prompt(t, workspace, session, "and tag 0.9.4 once it is merged")
	queued := f.h.WaitSlot(t, workspace, "agents.main", treeSays("and tag 0.9.4 once it is merged"))
	assert.False(t, treeSays("Send queued")(queued))

	f.h.Event(t, workspace, "agents.main", page+"/op/undo", "askOp", nil)

	doc := f.h.WaitSlot(t, workspace, "agents.main", shows(page))
	require.NoError(t, internalsdui.Validate(doc))
	assert.Contains(t, nodesWithID(doc, page)[0].Props["ask"], `"toast":"Send undone · nothing went to Claude"`)
}

func TestAskDocRejectedTreeIsValidAndSaysWriteWhy(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)
	page := askPageOf(session, res.Request)
	f.openAskPage(t, workspace, session, res.Request)

	f.h.Event(t, workspace, "agents.main", page, "ask", askEventText(t, map[string]any{"op": "reject"}))

	main := f.h.WaitSlot(t, workspace, "agents.main", both(shows(page+"/dock"), headerSays(`{"text":"Write why","tone":"warning","waits":true}`)))
	require.NoError(t, internalsdui.Validate(main))
	assert.Equal(t, "Write why", f.session(t, workspace, session).AskHeaderWord)
	f.h.WaitSlot(t, workspace, "agents.sidebar", treeSays(`"detail":"write why"`))
}

func TestAskDocChangeCopyCountsOnlyChangesAndCancelReturnsToTheSession(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAskEnv(t, askLongHold)
	request := f.askAnswerAll(t, workspace, session)
	require.NoError(t, f.askEvent(t, workspace, session, request, map[string]any{"op": "send"}))
	require.NoError(t, f.askEvent(t, workspace, session, request, map[string]any{"op": "sendNow"}))
	f.waitStatus(t, workspace, session, "done")
	f.h.Event(t, workspace, "agents.sidebar", session, "select", session)
	change := askPageOf(session, request) + "/record/op/change"
	f.h.WaitSlot(t, workspace, "agents.main", shows(change))
	f.h.Event(t, workspace, "agents.main", change, "askOp", nil)
	page := askPageOf(session, "ask-2")
	f.h.WaitSlot(t, workspace, "agents.main", shows(page))

	f.h.Event(t, workspace, "agents.main", page, "ask", askEventText(t, map[string]any{"op": "cancelChange"}))

	f.h.WaitSlot(t, workspace, "agents.main", shows(change))
	require.NoError(t, f.askEvent(t, workspace, session, request, map[string]any{"op": "change"}))
	require.NoError(t, f.askEvent(t, workspace, session, "ask-3", map[string]any{"op": "pick", "q": "backport", "value": "2"}))
	require.NoError(t, f.askEvent(t, workspace, session, "ask-3", map[string]any{"op": "send"}))
	dock := f.askView(t, workspace, session).AskDock
	require.NotNil(t, dock)
	assert.Equal(t, "1 change", dock.Line)
	assert.Equal(t, "Sending in %d s", dock.Short)
	held := f.h.WaitSlot(t, workspace, "agents.main", both(shows(askPageOf(session, "ask-3")+"/dock"), treeSays(`"text":"~~0.9.4, 0.8 LTS~~"`)))
	require.NoError(t, internalsdui.Validate(held))
}

func TestAskDocSentBarOffersTheNextWaitingSession(t *testing.T) {
	t.Parallel()
	f := start(t, asideScript(map[string]any{"match": "Answers to", "sleep": 3600000}), testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json"))
	workspace := f.workspace(t, newRepo(t))
	session := f.doneSession(t, workspace)
	other := f.doneSession(t, workspace)
	_, err := f.askDoc(t, workspace, other, askSource)
	require.NoError(t, err)
	require.NoError(t, f.run(t, workspace, "agents.rename", map[string]any{"session": other, "title": "Rate-limit notices"}, nil))
	request := f.askAnswerAll(t, workspace, session)
	require.NoError(t, f.askEvent(t, workspace, session, request, map[string]any{"op": "send"}))

	f.h.Event(t, workspace, "agents.sidebar", session, "select", session)

	next := askPageOf(session, request) + "/op/next"
	main := f.h.WaitSlot(t, workspace, "agents.main", shows(next))
	button := nodesWithID(main, next)[0]
	assert.Equal(t, "primary", button.Props["variant"])
	assert.Equal(t, "→ Rate-limit notices · 3 questions", button.Props["label"])
}
