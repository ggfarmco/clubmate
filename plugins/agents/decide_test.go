package main_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	commandAsk = "Run a command?"
)

func waitingScript() map[string]any {
	lasting := permissionScript()
	lasting["options"] = append(lasting["options"].([]map[string]string), map[string]string{"optionId": "always", "name": "Always", "kind": "allow_always"}, map[string]string{"optionId": "never", "name": "Never", "kind": "reject_always"})
	return map[string]any{"resume": true, "prompt": []map[string]any{
		{"match": "run lasting", "permission": lasting},
		{"match": "run tests", "permission": permissionScript()},
		{"match": "run twice", "permission": permissionScript()},
		{"match": "run twice", "permission": permissionScript()},
	}}
}

func (f *fixture) asks(t *testing.T, workspace, text, status string) string {
	t.Helper()
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, text)
	f.waitRecord(t, workspace, session, "to need the user", func(r record) bool { return r.NeedsYou && r.Status == status })
	return session
}

func nodesOf(n sdui.Node, match func(sdui.Node) bool) []sdui.Node {
	var out []sdui.Node
	if match(n) {
		out = append(out, n)
	}
	for _, c := range n.Children {
		out = append(out, nodesOf(c, match)...)
	}
	return out
}

func partOf(n sdui.Node, part string) (sdui.Node, bool) {
	found := nodesOf(n, func(n sdui.Node) bool {
		bits := strings.SplitN(n.ID, "/", 3)
		return len(bits) == 3 && bits[0] == "decide" && strings.HasPrefix(bits[2], part)
	})
	if len(found) == 0 {
		return sdui.Node{}, false
	}
	return found[0], true
}

func decisionScreen(t *testing.T, f *fixture, ws string) (*testutil.OpenScreen, sdui.Node) {
	t.Helper()
	page, err := f.h.ScreenClient(t).Open(t.Context(), ws, "agents.decide", nil)
	require.NoError(t, err)
	var root sdui.Node
	require.NoError(t, json.Unmarshal(page.Tree(), &root))
	return page, root
}

func TestDecisionFlowALateAnswerDoesNotDecideTheNextRequest(t *testing.T) {
	t.Parallel()
	f := start(t, waitingScript())
	ws := f.workspace(t, newRepo(t))
	session := f.asks(t, ws, "run twice", "waiting")
	first := f.session(t, ws, session).Pending[0]
	watch, err := f.h.ScreenClient(t).Open(t.Context(), ws, "agents.decide", sdui.Params{"session": session, "item": first})
	require.NoError(t, err)
	a, page := decisionScreen(t, f, ws)
	b, _ := decisionScreen(t, f, ws)
	allow, ok := partOf(page, "option/allow")
	require.True(t, ok, string(a.Tree()))
	start := make(chan struct{})
	type result struct {
		ok  bool
		err error
	}
	results := make(chan result, 2)
	for _, screen := range []*testutil.OpenScreen{a, b} {
		go func() {
			<-start
			res, err := screen.Act(t.Context(), allow.ID, "flowOption", nil)
			results <- result{res.OK, err}
		}()
	}
	close(start)
	successes := 0
	for range 2 {
		r := <-results
		require.NoError(t, r.err)
		if r.ok {
			successes++
		}
	}
	require.Equal(t, 1, successes)
	f.waitRecord(t, ws, session, "the second request", func(r record) bool { return len(r.Pending) == 1 && r.Pending[0] != first })
	for _, screen := range []*testutil.OpenScreen{a, b} {
		screen.Wait(t, func(w *testutil.ScreenWindow) bool { return shows(commandAsk)(w) && !showsID(allow.ID)(w) })
	}
	watch.Wait(t, shows(`"gone"`))
	require.False(t, act(t, watch, allow.ID, "flowOption", nil).OK)
	require.False(t, act(t, a, allow.ID, "flowOption", nil).OK)
	assert.Len(t, f.calls(t, "permission_response"), 1)
	assert.Len(t, f.session(t, ws, session).Pending, 1)
}

func TestDecisionFlowIsForTheUserOnly(t *testing.T) {
	t.Parallel()
	f := start(t, waitingScript())
	ws := f.workspace(t, newRepo(t))
	session := f.asks(t, ws, "run tests", "waiting")

	require.Error(t, f.runAs(t, ws, session, "agents.decide", map[string]any{}, nil))
	for _, plugin := range []string{"voice", "cron", "triggers", "remote"} {
		require.ErrorContains(t, f.h.PluginCall(t, plugin, "command.run", map[string]any{"id": "agents.decide", "workspaceId": ws, "args": map[string]any{}}), "only the user")
	}

	_, page := decisionScreen(t, f, ws)
	allow, ok := partOf(page, "option/allow")
	require.True(t, ok)
	event := map[string]any{"workspace": ws, "route": "agents.decide", "node": allow.ID, "action": "flowOption", "requestId": "other"}
	for _, plugin := range []string{"voice", "backlog"} {
		var got contract.ScreenActed
		require.NoError(t, f.h.PluginCallResult(t, plugin, "ui.act", event, &got))
		require.False(t, got.OK)
	}
	assert.Len(t, f.session(t, ws, session).Pending, 1)
	assert.Empty(t, f.calls(t, "permission_response"))
}

func TestDecisionFlowAnswersBoardRequestAfterUpgrade(t *testing.T) {
	f := start(t, nil)
	ws := f.workspace(t, newRepo(t))
	sid := f.doneSession(t, ws)
	require.Equal(t, agentsapi.AskWaiting, f.pluginAsk(t, ws, sid, "ba_1").State)
	request := f.session(t, ws, sid).Pending[0]
	f.restartPlugin(t, ws)
	screen, err := f.h.ScreenClient(t).Open(t.Context(), ws, "agents.decide", sdui.Params{"session": sid, "item": request})
	require.NoError(t, err)
	var root sdui.Node
	require.NoError(t, json.Unmarshal(screen.Tree(), &root))
	create, ok := partOf(root, "option/create")
	require.True(t, ok, string(screen.Tree()))
	got := act(t, screen, create.ID, "flowOption", nil)
	require.True(t, got.OK, got.Message)
	f.restartPlugin(t, ws)
	result := f.pluginAsk(t, ws, sid, "ba_1")
	require.Equal(t, agentsapi.AskAnswered, result.State)
	require.Equal(t, "create", result.Answer)
}

func TestOpenQueueUsesOnlySubmittedAnswers(t *testing.T) {
	f := start(t, map[string]any{"resume": true, "prompt": []map[string]any{{"echo": true}}})
	ws := f.workspace(t, newRepo(t))
	a, b := f.doneSession(t, ws), f.doneSession(t, ws)
	for _, sid := range []string{a, b} {
		addBuildQuestion(t, f, ws, sid)
	}
	page, err := f.h.ScreenClient(t).Open(t.Context(), ws, "agents.open", nil)
	require.NoError(t, err)
	page.Wait(t, showsID(b+"/open/oi-1"))
	batch := map[string]any{"sessions": []any{map[string]any{"session": b, "answers": []any{map[string]string{"item": "oi-1", "other": "after lunch"}}}}}
	checkAnswered(t, f, ws, false, b+"/open/oi-1")
	sent := act(t, page, "openQueue/send", "openSendAll", batch)
	require.True(t, sent.OK, sent.Message)
	checkAnswered(t, f, ws, true, b+"/open/oi-1")
	checkAnswered(t, f, ws, false, b+"/open/oi-1", a+"/open/oi-1")
	page.Wait(t, func(w *testutil.ScreenWindow) bool { return showsID(a+"/open/oi-1")(w) && !showsID(b+"/open/oi-1")(w) })
	require.False(t, act(t, page, "openQueue/send", "openSendAll", batch).OK)
	chat := f.openChat(t, ws, a)
	chat.Wait(t, showsID(a+"/open/send"))
	require.False(t, act(t, chat, a+"/open/send", "openSend", map[string]string{a + "/open/oi-9": "Yes"}).OK)
	got := act(t, chat, a+"/open/send", "openSend", map[string]string{a + "/open/oi-1": "Yes"})
	require.True(t, got.OK, got.Message)
	page.Wait(t, shows("Nothing open"))
}

func TestOneQuestionAnsweredFromChatAndDecide(t *testing.T) {
	f := start(t, map[string]any{"resume": true, "prompt": []map[string]any{{"match": "choose", "elicitation": askForm()}}})
	ws := f.workspace(t, newRepo(t))
	sid := f.asks(t, ws, "choose", "waiting")
	request := f.session(t, ws, sid).Pending[0]
	chat := f.openChat(t, ws, sid)
	node := sid + "/elicitation/" + request
	chat.Wait(t, showsID(node))
	rejectChatPlugin(t, f, ws, sid, node, "elicitation", map[string]string{node + "/f/0": "Redis"})
	require.Empty(t, f.calls(t, "elicitation_response"))
	sheet, err := f.h.ScreenClient(t).Open(t.Context(), ws, "agents.decide", sdui.Params{"session": sid, "item": request, "client": "phone"})
	require.NoError(t, err)
	var root sdui.Node
	require.NoError(t, json.Unmarshal(sheet.Tree(), &root))
	require.NotEmpty(t, root.ID)
	start := make(chan struct{})
	type result struct {
		ok      bool
		err     error
		message string
		value   string
	}
	done := make(chan result, 2)
	submit := func(page *testutil.OpenScreen, id, action, value string) {
		<-start
		got, err := page.Act(t.Context(), id, action, map[string]string{id + "/f/0": value})
		done <- result{got.OK, err, got.Message, value}
	}
	go submit(chat, node, "elicitation", "Postgres")
	go submit(sheet, root.ID, "flowAnswer", "Redis")
	close(start)
	x, y := <-done, <-done
	require.NoError(t, x.err)
	require.NoError(t, y.err)
	require.NotEqual(t, x.ok, y.ok, "%s / %s", x.message, y.message)
	f.waitStatus(t, ws, sid, "done")
	require.Len(t, f.calls(t, "elicitation_response"), 1)
	sheet.Wait(t, shows(`"gone"`))
	if y.ok {
		x = y
	}
	require.Contains(t, string(sheet.Tree()), "Answered elsewhere: "+x.value)
	chat.Wait(t, shows(x.value))
	checkAnswered(t, f, ws, true, node)
	checkAnswered(t, f, ws, false, node+"-other")
}

func TestACardOfNeedsYouIsAnsweredOverTheList(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true, "prompt": []map[string]any{{"match": "choose", "elicitation": askForm()}}})
	ws := f.workspace(t, newRepo(t))
	sid := f.asks(t, ws, "choose", "waiting")
	const asks, closes = "fc_00000000000000c1", "fc_00000000000000c2"
	entry := func(id, kind string) map[string]any {
		return map[string]any{"id": id, "title": "#12 Add a login", "text": "asks", "kind": kind, "card": map[string]any{"id": id, "title": "Add a login"}}
	}
	question := entry(asks, agentsapi.DecideQuestion)
	question["session"], question["request"] = sid, f.session(t, ws, sid).Pending[0]
	require.NoError(t, f.h.PluginCall(t, "factory", "command.run", map[string]any{"id": "agents.needs-set", "workspaceId": ws, "args": map[string]any{"home": "factory", "entries": []any{question, entry(closes, agentsapi.DecideYours)}}}))
	client := f.h.ScreenClient(t)
	list, err := client.Open(t.Context(), ws, "agents.list", nil)
	require.NoError(t, err)
	list.Wait(t, shows(asks))
	var spaces map[string]struct {
		Waiting []struct {
			ID       string
			NeedsKey string
			Answer   *contract.NotificationOpen
		}
	}
	require.NoError(t, f.run(t, ws, "agents.activity", map[string]any{}, &spaces))
	answers, key := map[string]string{}, ""
	for _, row := range spaces[ws].Waiting {
		if row.Answer != nil {
			key = row.NeedsKey
			answers[row.ID] = row.Answer.Page
		}
	}
	require.Equal(t, map[string]string{asks: "decide?card=" + asks}, answers)

	other := act(t, list, "sessions", "select", "mirror:card:"+closes)
	require.True(t, other.OK, other.Message)
	require.Equal(t, "factory.card", other.Nav.Push.Route)
	opened := act(t, list, "sessions", "select", "mirror:card:"+asks)
	require.True(t, opened.OK, opened.Message)
	require.Equal(t, "agents.decide", opened.Nav.Push.Route)

	page, err := client.Open(t.Context(), ws, "agents.decide", opened.Nav.Push.Params)
	require.NoError(t, err)
	var root sdui.Node
	require.NoError(t, json.Unmarshal(page.Tree(), &root))
	require.NotContains(t, string(page.Tree()), "Later")
	got := act(t, page, root.ID, "flowAnswer", map[string]string{root.ID + "/f/0": "Redis"})
	require.True(t, got.OK, got.Message)
	require.NotNil(t, got.Nav)
	require.True(t, got.Nav.Pop)
	require.NotEmpty(t, key)
	require.Contains(t, string(got.Current), `"answered":{"key":"`+key+`"`)
	f.waitStatus(t, ws, sid, "done")
	require.Len(t, f.calls(t, "elicitation_response"), 1)
}

func TestLaterChangesOnlyTheCallingDecisionRoute(t *testing.T) {
	f := start(t, waitingScript())
	ws := f.workspace(t, newRepo(t))
	f.asks(t, ws, "run tests", "waiting")
	first, root := decisionScreen(t, f, ws)
	other, _ := decisionScreen(t, f, ws)
	later := act(t, first, root.ID+"/page", "flowLater", nil)
	require.True(t, later.OK, later.Message)
	require.NotNil(t, later.Nav)
	require.NotNil(t, later.Nav.Replace)
	require.NotContains(t, string(later.Current), "answered")
	deferred, err := f.h.ScreenClient(t).Open(t.Context(), ws, "agents.decide", later.Nav.Replace.Params)
	require.NoError(t, err)
	require.Contains(t, string(deferred.Tree()), "You put off")
	require.Contains(t, string(other.Tree()), commandAsk)
	var end sdui.Node
	require.NoError(t, json.Unmarshal(deferred.Tree(), &end))
	again := act(t, deferred, end.ID+"/again", "flowAgain", nil)
	require.True(t, again.OK, again.Message)
	require.Empty(t, again.Nav.Replace.Params["later"])
}

func addBuildQuestion(t *testing.T, f *fixture, ws, sid string) {
	t.Helper()
	var out struct{ Items []string }
	require.NoError(t, f.run(t, ws, "agents.open-items", map[string]any{"session": sid, "items": []map[string]any{{"kind": "decision", "quote": "I can build", "header": "Build", "question": "Build now?", "options": []string{"Yes", "No"}, "descriptions": []string{"Build", "Wait"}}}}, &out))
	require.Equal(t, []string{"oi-1"}, out.Items)
}

func rejectChatPlugin(t *testing.T, f *fixture, ws, sid, node, action string, value any) {
	t.Helper()
	event := map[string]any{"workspace": ws, "route": "agents.session", "params": sdui.Params{"session": sid}, "node": node, "action": action, "value": value, "requestId": "other"}
	for _, plugin := range []string{"voice", "backlog"} {
		var got contract.ScreenActed
		require.NoError(t, f.h.PluginCallResult(t, plugin, "ui.act", event, &got))
		require.False(t, got.OK)
	}
}

func TestChatBoardPermissionRequiresOwner(t *testing.T) {
	f := start(t, nil)
	ws := f.workspace(t, newRepo(t))
	sid := f.doneSession(t, ws)
	f.pluginAsk(t, ws, sid, "ba_1")
	req := f.session(t, ws, sid).Pending[0]
	chat := f.openChat(t, ws, sid)
	node := sid + "/permission/" + req
	chat.Wait(t, showsID(node))
	value := map[string]string{"session": sid, "request": req, "option": "create"}
	rejectChatPlugin(t, f, ws, sid, node, "permission", value)
	require.Equal(t, agentsapi.AskWaiting, f.pluginAsk(t, ws, sid, "ba_1").State)
	got := act(t, chat, node, "permission", value)
	require.True(t, got.OK, got.Message)
	require.Equal(t, "create", f.pluginAsk(t, ws, sid, "ba_1").Answer)
}

func TestPhoneOpensAnsweredPermission(t *testing.T) {
	f := start(t, waitingScript())
	ws := f.workspace(t, newRepo(t))
	sid := f.asks(t, ws, "run tests", "waiting")
	pending := f.session(t, ws, sid)
	require.NotNil(t, pending.PendingSummary)
	require.Equal(t, "tests", pending.PendingSummary.Text)
	req := pending.Pending[0]
	chat := f.openChat(t, ws, sid)
	node := sid + "/permission/" + req
	chat.Wait(t, showsID(node))
	checkAnswered(t, f, ws, false, node)
	require.Error(t, f.runAs(t, ws, sid, "agents.answer-status", map[string]any{"targets": []string{node}}, nil))
	got := act(t, chat, node, "permission", map[string]string{"session": sid, "request": req, "option": "allow"})
	require.True(t, got.OK, got.Message)
	f.waitStatus(t, ws, sid, "done")
	checkAnswered(t, f, ws, true, node)
	page, err := f.h.ScreenClient(t).Open(t.Context(), ws, "agents.decide", sdui.Params{"session": sid, "item": req, "client": "phone"})
	require.NoError(t, err)
	page.Wait(t, shows(`"gone"`))
	require.Contains(t, string(page.Tree()), sid)
}

func TestOpenQueueKeyTargetsOneSession(t *testing.T) {
	f := start(t, asideScript(), testutil.BuildPluginDir(t, "clubmate/plugins/backlog", "plugins/backlog/plugin.json"))
	ws := f.workspace(t, newRepo(t))
	a, b := f.doneSession(t, ws), f.doneSession(t, ws)
	addBuildQuestion(t, f, ws, a)
	addBuildQuestion(t, f, ws, b)
	page, err := f.h.ScreenClient(t).Open(t.Context(), ws, "agents.open", nil)
	require.NoError(t, err)
	page.Wait(t, showsID(b+"/open/oi-1"))
	key := func(sid, k string) contract.ScreenActed {
		return act(t, page, "openQueue", "openKey", map[string]any{"session": sid, "items": []string{"oi-1"}, "key": k})
	}
	require.False(t, key("", "delete").OK)
	aside := key(b, "1")
	require.True(t, aside.OK, aside.Message)
	require.NotNil(t, aside.Nav)
	require.Equal(t, b, aside.Nav.Push.Params["session"])
	later := key(b, "l")
	require.True(t, later.OK, later.Message)
	no := key(b, "delete")
	require.True(t, no.OK, no.Message)
	require.False(t, key(b, "delete").OK)
	page.Wait(t, func(w *testutil.ScreenWindow) bool { return showsID(a+"/open/oi-1")(w) && !showsID(b+"/open/oi-1")(w) })
	filed := key(a, "b")
	require.True(t, filed.OK, filed.Message)
	page.Wait(t, shows("Nothing open"))
}

func TestFoldedResultAcceptsItsOpenFields(t *testing.T) {
	f := start(t, map[string]any{"resume": true, "prompt": []map[string]any{
		{"match": "edit", "run": writesNote},
		{"match": "edit", "update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "e1", "title": "Edit note.md", "kind": "edit", "status": "completed", "locations": []map[string]any{{"path": "note.md"}}}},
		{"echo": true},
	}})
	ws := f.workspace(t, newRepo(t))
	sid := f.editedSession(t, ws)
	addBuildQuestion(t, f, ws, sid)
	chat := f.openChat(t, ws, sid)
	prefix := "page:" + sid + "/open/"
	chat.Wait(t, showsID(prefix+"oi-1"))
	require.Contains(t, string(chat.Tree()), prefix+"oi-1/other")
	require.False(t, act(t, chat, prefix+"send", "openSend", map[string]string{sid + "/open/oi-1": "No"}).OK)
	got := act(t, chat, prefix+"send", "openSend", map[string]string{prefix + "oi-1": "Yes", prefix + "oi-1/other": "after lunch"})
	require.True(t, got.OK, got.Message)
	require.Zero(t, f.session(t, ws, sid).OpenCount)
}

func checkAnswered(t *testing.T, f *fixture, ws string, want bool, targets ...string) {
	t.Helper()
	var result map[string]bool
	require.NoError(t, f.run(t, ws, "agents.answer-status", map[string]any{"targets": targets}, &result))
	require.Equal(t, want, result["answered"])
}
