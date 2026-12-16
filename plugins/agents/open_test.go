package main_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

type openItem struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	State    string `json:"state"`
	Answer   string `json:"answer"`
	Task     int    `json:"task"`
	Number   int    `json:"number"`
	Question string `json:"question"`
	Label    string `json:"label"`
}

type openPosted struct {
	Items []string `json:"items"`
	Open  []struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	} `json:"open"`
	Handed bool `json:"handed"`
}

var echoScript = map[string]any{"prompt": []map[string]any{{"echo": true}}}

func decision(header string) map[string]any {
	return map[string]any{"kind": "decision", "header": header, "question": "Which " + header + "?", "quote": "About " + header + ".", "options": []string{"One", "Two"}, "descriptions": []string{"First", "Second"}}
}

func offer(label string) map[string]any {
	return map[string]any{"kind": "offer", "label": label, "quote": "I could " + label + "."}
}

func backlogDir(t *testing.T) string {
	t.Helper()
	return testutil.BuildPluginDir(t, "clubmate/plugins/backlog", "plugins/backlog/plugin.json")
}

func (f *fixture) doneSession(t *testing.T, workspace string) string {
	t.Helper()
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "done")
	f.waitStatus(t, workspace, session, "done")
	testutil.Eventually(t, func() bool { return f.session(t, workspace, session).AgentSessionID != "" }, wait)
	return session
}

func (f *fixture) postItems(t *testing.T, workspace, session string, items ...map[string]any) openPosted {
	t.Helper()
	var out openPosted
	require.NoError(t, f.run(t, workspace, "agents.open-items", map[string]any{"session": session, "items": items}, &out))
	return out
}

func (f *fixture) waitDoneTurns(t *testing.T, session string, turns int) {
	t.Helper()
	testutil.Eventually(t, func() bool { return f.doneTurns(t, session) == turns }, wait)
}

func (f *fixture) openEntry(t *testing.T, workspace, session string) entry {
	t.Helper()
	for _, en := range f.transcript(t, workspace, session).Entries {
		if en.Kind == "openItems" {
			return en
		}
	}
	return entry{}
}

func (f *fixture) taskText(t *testing.T, workspace string, id int) string {
	t.Helper()
	var task struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		Status      string `json:"status"`
	}
	require.NoError(t, f.run(t, workspace, "backlog.get", map[string]any{"id": id}, &task))
	return task.Status + "\n" + task.Title + "\n" + task.Description
}

func TestOpenItemsLeaveTheSessionDoneAndSurviveARestart(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true, "prompt": []map[string]any{{"echo": true}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.doneSession(t, workspace)

	posted := f.postItems(t, workspace, session, decision("Lists"), offer("add a screen"))

	assert.Equal(t, []string{"oi-1", "oi-2"}, posted.Items)
	rec := f.session(t, workspace, session)
	assert.Equal(t, "done", rec.Status)
	assert.False(t, rec.NeedsYou)
	assert.Equal(t, 2, rec.OpenCount)
	assert.Equal(t, [2]int{1, 1}, [2]int{rec.OpenDecisions, rec.OpenOffers})
	assert.Equal(t, "open", rec.Group)
	assert.NotEmpty(t, rec.OpenSince)

	f.restartPlugin(t, workspace)

	restored := f.waitRecord(t, workspace, session, "listed after the restart", func(r record) bool { return r.ID != "" })
	assert.Equal(t, 2, restored.OpenCount, "open count restored from the stored record")
	items := f.openEntry(t, workspace, session).Items
	require.Len(t, items, 2)
	assert.Equal(t, openItem{ID: "oi-1", Kind: "decision", State: "open", Number: 1, Question: "Which Lists?"}, items[0])
	assert.Equal(t, []string{"oi-3"}, f.postItems(t, workspace, session, offer("more")).Items)
}

func TestAgentPostsItemsForItsOwnSessionOnly(t *testing.T) {
	t.Parallel()
	f := start(t, echoScript)
	workspace := f.workspace(t, newRepo(t))
	session := f.doneSession(t, workspace)
	other := f.doneSession(t, workspace)
	args := map[string]any{"items": []map[string]any{offer("a")}}

	require.NoError(t, f.runAs(t, workspace, session, "agents.open-items", args, nil))

	args["session"] = other
	assert.ErrorContains(t, f.runAs(t, workspace, session, "agents.open-items", args, nil), "its own session")
	assert.Error(t, f.runAs(t, workspace, session, "agents.open-no", map[string]any{"session": session}, nil))
	assert.Equal(t, 1, f.session(t, workspace, session).OpenCount)
}

func TestOnlyTheUserAnswersOpenItems(t *testing.T) {
	t.Parallel()
	f := start(t, echoScript)
	workspace := f.workspace(t, newRepo(t))
	session := f.doneSession(t, workspace)
	f.postItems(t, workspace, session, decision("Lists"), offer("a"))

	for command, args := range map[string]map[string]any{
		"agents.open-answer":  {"session": session, "offers": []string{"oi-2"}},
		"agents.open-no":      {"session": session, "items": []string{"oi-1"}},
		"agents.open-later":   {"session": session},
		"agents.open-backlog": {"session": session, "items": []string{"oi-1"}},
		"agents.open-convert": {"session": session},
	} {
		assert.ErrorContains(t, f.runFrom(t, workspace, session, command, args, nil), "only the user answers open items", command)
	}
	assert.Equal(t, 2, f.session(t, workspace, session).OpenCount)
}

func TestAgentWithdrawsStaleItemsAndTheCardHasNoLimit(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true, "prompt": []map[string]any{{"echo": true}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.doneSession(t, workspace)
	f.postItems(t, workspace, session, decision("a"), decision("b"), decision("c"), decision("d"), offer("e"), offer("f"), offer("g"), offer("h"), offer("i"))
	require.Equal(t, 9, f.session(t, workspace, session).OpenCount)

	var swapped openPosted
	require.NoError(t, f.run(t, workspace, "agents.open-items", map[string]any{"session": session, "withdraw": []string{"oi-1", "oi-5"}, "items": []map[string]any{decision("j")}}, &swapped))

	assert.Equal(t, []string{"oi-10"}, swapped.Items)
	require.Len(t, swapped.Open, 8)
	assert.Equal(t, "oi-2", swapped.Open[0].ID)
	assert.Equal(t, "j: Which j?", swapped.Open[7].Text)
	assert.ErrorContains(t, f.run(t, workspace, "agents.open-items", map[string]any{"session": session, "withdraw": []string{"oi-1"}}, nil), "not an open item of this session: oi-1")

	f.restartPlugin(t, workspace)

	restored := f.waitRecord(t, workspace, session, "listed after the restart", func(r record) bool { return r.ID != "" })
	assert.Equal(t, 8, restored.OpenCount)
	items := f.openEntry(t, workspace, session).Items
	require.Len(t, items, 8)
	assert.Equal(t, openItem{ID: "oi-2", Kind: "decision", State: "open", Number: 1, Question: "Which b?"}, items[0])
	assert.Equal(t, "oi-6", items[3].ID)
}

func TestAgentClosesItemsTheUserAnsweredInAMessage(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true, "prompt": []map[string]any{{"echo": true}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.doneSession(t, workspace)
	f.postItems(t, workspace, session, decision("Lists"), offer("add a screen"), offer("old"))
	answered := func(id, answer string) map[string]any {
		return map[string]any{"answered": []map[string]any{{"id": id, "answer": answer}}}
	}

	f.agentPrompt(t, workspace, session, "the user said yes")
	f.waitDoneTurns(t, session, 2)
	require.ErrorContains(t, f.runAs(t, workspace, session, "agents.open-items", answered("oi-1", "Two"), nil), "no message from the user")

	f.prompt(t, workspace, session, "the second, and do it")
	f.waitDoneTurns(t, session, 3)
	require.ErrorContains(t, f.runAs(t, workspace, session, "agents.open-items", answered("oi-9", "Two"), nil), "not an open item of this session: oi-9")
	both := answered("oi-1", "Two")
	both["withdraw"], both["items"] = []string{"oi-3"}, []map[string]any{offer("more")}
	var out openPosted
	require.NoError(t, f.runAs(t, workspace, session, "agents.open-items", both, &out))
	assert.Equal(t, []string{"oi-4"}, out.Items)
	require.Len(t, out.Open, 2)
	require.ErrorContains(t, f.runAs(t, workspace, session, "agents.open-items", answered("oi-4", "yes"), nil), "no message from the user")

	f.restartPlugin(t, workspace)
	f.waitRecord(t, workspace, session, "listed after the restart", func(r record) bool { return r.ID != "" })
	require.NoError(t, f.runAs(t, workspace, session, "agents.open-items", answered("oi-2", "do it"), nil))

	en := f.openEntry(t, workspace, session)
	assert.Equal(t, "Claude closed from your message: Lists → Two; add a screen → do it", en.Line)
	assert.Equal(t, openItem{ID: "oi-1", Kind: "decision", State: "answered", Answer: "Two", Question: "Which Lists?"}, en.Items[0])
	assert.Equal(t, 1, f.session(t, workspace, session).OpenCount)
	assert.Len(t, f.calls(t, "session/prompt"), 3)
}

func TestOnlyTheUsersMessageTellsTheAgentItsOpenItems(t *testing.T) {
	t.Parallel()
	gate := holdFile(t)
	f := start(t, map[string]any{"steering": true, "prompt": []map[string]any{{"match": "long", "wait": gate}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.doneSession(t, workspace)
	f.postItems(t, workspace, session, decision("Lists"), offer("add a screen"))
	const ids = `oi-1 \"Lists: Which Lists?\"; oi-2 \"add a screen\"`

	f.agentPrompt(t, workspace, session, "from an agent")
	f.waitDoneTurns(t, session, 2)
	f.prompt(t, workspace, session, "long")
	f.waitStatus(t, workspace, session, "running")
	f.waitPrompt(t, "long")
	f.prompt(t, workspace, session, "steered")
	f.waitCall(t, "_session/steering", func(c fakeCall) bool {
		return strings.Contains(string(c.Params), ids) && strings.Contains(string(c.Params), "steered")
	})
	write(t, gate, "")
	f.waitStatus(t, workspace, session, "done")

	for _, c := range f.calls(t, "session/prompt") {
		assert.Equal(t, promptText(t, c) == "long", strings.Contains(string(c.Params), ids), promptText(t, c))
	}
	for _, en := range f.transcript(t, workspace, session).Entries {
		assert.NotContains(t, en.Text, "[Clubmate open items]")
	}
}

func TestAnswerToARunningSessionIsQueuedNotSteered(t *testing.T) {
	t.Parallel()
	gate := holdFile(t)
	f := start(t, map[string]any{"steering": true, "prompt": []map[string]any{{"match": "long", "wait": gate}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.doneSession(t, workspace)
	f.postItems(t, workspace, session, offer("add a screen"))
	f.prompt(t, workspace, session, "long")
	f.waitStatus(t, workspace, session, "running")

	require.NoError(t, f.run(t, workspace, "agents.open-answer", map[string]any{"session": session, "offers": []string{"oi-1"}}, nil))
	write(t, gate, "")

	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return promptText(t, c) == "Answers: do: add a screen" })
	assert.Empty(t, f.calls(t, "_session/steering"))
}

func TestItemTheQueuedAnswerCoversIsNotPostedAgain(t *testing.T) {
	t.Parallel()
	hold := filepath.Join(t.TempDir(), "hold")
	f := start(t, map[string]any{"prompt": []map[string]any{{"match": "long", "wait": hold}, {"echo": true}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.doneSession(t, workspace)
	f.postItems(t, workspace, session, offer("drop the branch"))
	f.prompt(t, workspace, session, "long")
	f.waitPrompt(t, "long")
	require.NoError(t, f.run(t, workspace, "agents.open-answer", map[string]any{"session": session, "offers": []string{"oi-1"}}, nil))

	posted := f.postItems(t, workspace, session, offer("Drop the branch"), offer("write the docs"))

	assert.ElementsMatch(t, []string{"oi-1", "oi-2"}, posted.Items)
	assert.Equal(t, 1, f.session(t, workspace, session).OpenCount)

	write(t, hold, "")
	f.waitPrompt(t, "Answers: do: drop the branch")
	f.waitStatus(t, workspace, session, "done")

	again := f.postItems(t, workspace, session, offer("drop the branch"))

	assert.Equal(t, []string{"oi-3"}, again.Items)
	assert.Equal(t, 2, f.session(t, workspace, session).OpenCount)
}

func TestItemDeclinedInARunningTurnIsNotPostedAgain(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"match": "long", "wait": filepath.Join(t.TempDir(), "hold")}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.doneSession(t, workspace)
	f.postItems(t, workspace, session, decision("Lists"))
	f.prompt(t, workspace, session, "long")
	f.waitPrompt(t, "long")
	require.NoError(t, f.run(t, workspace, "agents.open-no", map[string]any{"session": session}, nil))

	posted := f.postItems(t, workspace, session, decision("Lists"))

	assert.Equal(t, []string{"oi-1"}, posted.Items)
	assert.Equal(t, 0, f.session(t, workspace, session).OpenCount)
}

func TestOpenBadgeUnfoldsAndAnchorsTheCard(t *testing.T) {
	t.Parallel()
	f := start(t, echoScript)
	workspace := f.workspace(t, newRepo(t))
	session := f.doneSession(t, workspace)
	f.postItems(t, workspace, session, offer("add a screen"))
	require.NoError(t, f.run(t, workspace, "agents.open-later", map[string]any{"session": session}, nil))
	badge := session + "/open/badge"
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		headers := cardsOf(n, "header")
		return len(headers) == 1 && strings.Contains(fmt.Sprint(headers[0].Props["badges"]), badge) && len(nodesWithID(n, session+"/open/keys")) == 0
	})

	f.h.Event(t, workspace, "agents.main", session+"/context/toggle", "context", nil)
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(cardsOf(n, "transcript")) == 0 })

	f.h.Event(t, workspace, "agents.main", badge, "openReveal", nil)

	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		transcripts := cardsOf(n, "transcript")
		return len(nodesWithID(n, session+"/open/keys")) == 1 && len(transcripts) == 1 && transcripts[0].Props["anchor"] == session+"/open/keys"
	})
	require.NoError(t, f.run(t, workspace, "agents.open-later", map[string]any{"session": session}, nil))
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(nodesWithID(n, session+"/open/keys")) == 0 })
}

func TestClosingASessionMovesItsItemsToTheBacklog(t *testing.T) {
	t.Parallel()
	f := start(t, echoScript, backlogDir(t))
	workspace := f.workspace(t, newRepo(t))
	session := f.doneSession(t, workspace)
	f.postItems(t, workspace, session, offer("add a screen"))

	require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": session}, nil))

	testutil.Eventually(t, func() bool { return f.session(t, workspace, session).OpenCount == 0 }, wait)
	task := f.openEntry(t, workspace, session).Items[0].Task
	assert.Contains(t, f.taskText(t, workspace, task), "add a screen")
}

func TestOpenItemsHoldOffAutoClose(t *testing.T) {
	t.Parallel()
	const after = 300 * time.Millisecond
	f := startEnv(t, []string{"CLUBMATE_AGENTS_CLOSE_AFTER=" + after.String()}, echoScript,
		testutil.BuildPluginDir(t, "clubmate/plugins/cron", "plugins/cron/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/triggers", "plugins/triggers/plugin.json"))
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.postItems(t, workspace, session, offer("add a screen"))
	f.prompt(t, workspace, session, "done")
	f.waitStatus(t, workspace, session, "done")

	testutil.Never(t, func() bool { return f.session(t, workspace, session).Status != "done" }, 3*after)

	require.NoError(t, f.run(t, workspace, "agents.open-no", map[string]any{"session": session}, nil))
	f.waitStatus(t, workspace, session, "closed")
}

func (f *fixture) openCardSlot(t *testing.T, workspace, session string) {
	t.Helper()
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(nodesWithID(n, session+"/open/keys")) == 1 })
}

func nodesWithID(n sdui.Node, id string) []sdui.Node {
	var out []sdui.Node
	if n.ID == id {
		out = append(out, n)
	}
	for _, c := range n.Children {
		out = append(out, nodesWithID(c, id)...)
	}
	return out
}

func (f *fixture) waitPrompt(t *testing.T, text string) {
	t.Helper()
	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return promptText(t, c) == text })
}

func TestCardKeysPickAndSendOneTurn(t *testing.T) {
	t.Parallel()
	f := start(t, echoScript)
	workspace := f.workspace(t, newRepo(t))
	session := f.doneSession(t, workspace)
	f.postItems(t, workspace, session, decision("Lists"), offer("add a screen"))
	f.openCardSlot(t, workspace, session)

	keys := session + "/open/keys"
	f.h.Event(t, workspace, "agents.main", keys, "openKey", "2")
	f.h.Event(t, workspace, "agents.main", keys, "openKey", "j")
	f.h.Event(t, workspace, "agents.main", keys, "openKey", "x")
	f.h.Event(t, workspace, "agents.main", keys, "openKey", "cmd+return")

	f.waitPrompt(t, "Answers: Lists → Two; do: add a screen")
	assert.Zero(t, f.session(t, workspace, session).OpenCount)
}

func TestComposerSendCarriesTheCardsPicks(t *testing.T) {
	t.Parallel()
	f := start(t, echoScript)
	workspace := f.workspace(t, newRepo(t))
	session := f.doneSession(t, workspace)
	f.postItems(t, workspace, session, decision("Lists"), decision("Grouping"))
	f.openCardSlot(t, workspace, session)

	f.h.Event(t, workspace, "agents.main", session+"/open", "openDraft", map[string]any{session + "/open/oi-1": "One"})
	f.h.Event(t, workspace, "agents.main", session+"/composer/0", "send", map[string]any{"text": "and hurry"})

	f.waitPrompt(t, "Answers: Lists → One\n\nand hurry")
	assert.Equal(t, 1, f.session(t, workspace, session).OpenCount)
}

func TestQueueSendsAnswersPerSession(t *testing.T) {
	t.Parallel()
	f := start(t, echoScript)
	workspace := f.workspace(t, newRepo(t))
	first := f.doneSession(t, workspace)
	second := f.doneSession(t, workspace)
	f.postItems(t, workspace, first, decision("Lists"))
	f.postItems(t, workspace, second, decision("Grouping"), offer("add a screen"))

	require.NoError(t, f.run(t, workspace, "agents.open-toggle", map[string]any{}, nil))
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(nodesWithID(n, "openQueue")) == 1 })
	f.h.Event(t, workspace, "agents.main", "openQueue", "openKey", "1")
	f.h.Event(t, workspace, "agents.main", "openQueue", "openKey", "j")
	f.h.Event(t, workspace, "agents.main", "openQueue", "openKey", "2")
	f.h.Event(t, workspace, "agents.main", "openQueue", "openKey", "cmd+return")

	f.waitPrompt(t, "Answers: Lists → One")
	f.waitPrompt(t, "Answers: Grouping → Two")
	assert.Equal(t, 1, f.session(t, workspace, second).OpenCount)
}
