package main_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/plugins/internal/agentsapi"
)

const cardAskSource = `<title>How the shop syncs</title>
<p>The sync keeps its state in a store.</p>
<cm-ask id="question-0" header="Store">Which store?<cm-option recommended label="Postgres">Relational</cm-option><cm-option label="Redis">Fast</cm-option></cm-ask>
<p>A cache makes reads fast.</p>
<cm-ask id="other" header="Cache">Which cache?<cm-option recommended label="None">None</cm-option><cm-option label="Redis">Fast</cm-option></cm-ask>`

func askForm() map[string]any {
	options := []map[string]any{{"const": "Postgres", "title": "Postgres", "description": "Relational"}, {"const": "Redis", "title": "Redis"}}
	return map[string]any{"mode": "form", "toolCallId": "ask1", "message": "Which store?", "requestedSchema": map[string]any{"type": "object", "properties": map[string]any{
		"question_0": map[string]any{"type": "string", "title": "Store", "oneOf": options},
		"question_1": map[string]any{"type": "string", "title": "Cache", "oneOf": options},
	}}}
}

func (f *fixture) asFactory(t *testing.T, workspace, command string, args, out any) error {
	t.Helper()
	return f.h.PluginCallResult(t, "factory", "command.run", map[string]any{"id": command, "workspaceId": workspace, "args": args}, out)
}

func (f *fixture) cardSession(t *testing.T, workspace, prompt string) string {
	t.Helper()
	var out struct {
		Session string `json:"session"`
	}
	card := agentsapi.Card{Board: "fb_1", ID: "fc_1", Number: 12, Title: "Shop", Role: "Analyst", Step: "analysis"}
	require.NoError(t, f.asFactory(t, workspace, "agents.new", map[string]any{"card": card, "prompt": prompt}, &out))
	return out.Session
}

func (f *fixture) askRow(t *testing.T, workspace, session string) agentsapi.Session {
	t.Helper()
	var list []agentsapi.Session
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &list))
	for _, s := range list {
		if s.ID == session {
			return s
		}
	}
	return agentsapi.Session{}
}

func (f *fixture) waitAskWait(t *testing.T, workspace, session, state string) agentsapi.Session {
	t.Helper()
	var got agentsapi.Session
	ok := testutil.Poll(func() bool {
		got = f.askRow(t, workspace, session)
		if got.AskWait == nil {
			return state == ""
		}
		return got.AskWait.State == state
	}, wait)
	require.True(t, ok, "wait %q never came: %+v %+v", state, got.Status, got.AskWait)
	return got
}

func (f *fixture) sendAskDoc(t *testing.T, workspace, session string) string {
	t.Helper()
	file := filepath.Join(f.session(t, workspace, session).Worktree, "ask.html")
	write(t, file, cardAskSource)
	var out struct {
		Request string `json:"request"`
	}
	require.NoError(t, f.runFrom(t, workspace, session, "agents.ask-doc", map[string]any{"path": file}, &out))
	return out.Request
}

func TestCardSessionAsksInADoc(t *testing.T) {
	t.Parallel()
	gate, last := filepath.Join(t.TempDir(), "gate"), filepath.Join(t.TempDir(), "last")
	f := startEnv(t, []string{"CLUBMATE_ASKDOC_HOLD_MS=3600000", "CLUBMATE_AGENTS_CLOSE_AFTER=300ms"}, map[string]any{"steering": true, "resume": true, "prompt": []map[string]any{{"match": "go", "elicitation": askForm()}, {"match": "go", "wait": gate}, {"match": "over", "wait": last}}},
		testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/cron", "plugins/cron/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/triggers", "plugins/triggers/plugin.json"))
	repo := newRepo(t)
	write(t, filepath.Join(repo, ".git", "info", "exclude"), "ask.html\n")
	ws := f.workspace(t, repo)
	session := f.cardSession(t, ws, "go")
	f.waitStatus(t, ws, session, "waiting")
	request := f.session(t, ws, session).Pending[0]
	press := map[string]any{"session": session, "request": request, "action": "askdoc", "answers": []map[string]string{{"key": "question_0", "value": "Postgres"}}}

	other := f.newSession(t, ws)
	require.Error(t, f.runAs(t, ws, other, "agents.elicitation", press, nil))
	require.ErrorContains(t, f.h.PluginCall(t, "factory", "command.run", map[string]any{"id": "agents.elicitation", "workspaceId": ws, "args": press, "caller": other}), "only the user")
	require.NoError(t, f.asFactory(t, ws, "agents.elicitation", press, nil))

	row := f.waitAskWait(t, ws, session, agentsapi.AskWaitWriting)
	assert.False(t, row.NeedsYou)
	assert.Equal(t, []int{2, 1}, []int{row.AskWait.Questions, row.AskWait.Answered})
	write(t, gate, "")

	row = f.waitAskWait(t, ws, session, agentsapi.AskWaitNone)
	assert.True(t, row.NeedsYou)
	f.restartPlugin(t, ws)
	row = f.waitAskWait(t, ws, session, agentsapi.AskWaitNone)
	assert.True(t, row.NeedsYou)

	doc := f.sendAskDoc(t, ws, session)
	row = f.waitAskWait(t, ws, session, agentsapi.AskWaitWaits)
	event := func(ev string, out any) error {
		return f.asFactory(t, ws, "agents.ask-doc-event", map[string]any{"session": session, "request": doc, "event": ev}, out)
	}
	comment := map[string]any{"session": session, "request": doc, "requestId": "rq_1234567890abcdef", "event": `{"op":"comment","b":"b1","text":"only once","previous":""}`}
	require.NoError(t, f.asFactory(t, ws, "agents.ask-doc-event", comment, nil))
	f.restartPlugin(t, ws)
	comment["event"] = `{"op":"comment","b":"b1","text":"duplicate","previous":""}`
	require.NoError(t, f.asFactory(t, ws, "agents.ask-doc-event", comment, nil))
	check := openQuestions(t, f.h.ScreenClient(t), ws, session, doc)
	require.Contains(t, string(check.Tree()), "only once")
	require.NotContains(t, string(check.Tree()), "duplicate")
	require.NoError(t, event(`{"op":"pick","q":"question-0","value":"1"}`, nil))
	require.NoError(t, event(`{"op":"pick","q":"other","value":"1"}`, nil))
	require.NoError(t, event(`{"op":"send"}`, nil))
	row = f.waitAskWait(t, ws, session, agentsapi.AskWaitHeld)
	assert.False(t, row.NeedsYou)
	require.NoError(t, event(`{"op":"undo"}`, nil))
	row = f.waitAskWait(t, ws, session, agentsapi.AskWaitWaits)
	assert.NotEmpty(t, row.AskWait.Notice)
	require.NoError(t, event(`{"op":"send"}`, nil))
	require.NoError(t, event(`{"op":"sendNow"}`, nil))
	f.waitAskWait(t, ws, session, "")
	f.waitStatus(t, ws, session, "closed")

	over := f.cardSession(t, ws, "over")
	f.waitStatus(t, ws, over, "running")
	f.sendAskDoc(t, ws, over)
	write(t, last, "")
	f.waitAskWait(t, ws, over, agentsapi.AskWaitWaits)
	var reply agentsapi.CloseReply
	require.NoError(t, f.asFactory(t, ws, "agents.close", map[string]any{"session": over, "ifDone": true}, &reply))
	assert.True(t, reply.Closed)
	require.NoError(t, f.asFactory(t, ws, "agents.resume", map[string]any{"session": over}, nil))
	assert.False(t, f.askRow(t, ws, over).NeedsYou)
}
