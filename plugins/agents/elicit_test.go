package main_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

func askScript(multi bool) map[string]any {
	options := []map[string]any{
		{"const": "Postgres", "title": "Postgres", "description": "Relational"},
		{"const": "Redis", "title": "Redis"},
	}
	question := map[string]any{"type": "string", "title": "Store", "oneOf": options}
	if multi {
		question = map[string]any{"type": "array", "title": "Store", "items": map[string]any{"anyOf": options}}
	}
	properties := map[string]any{
		"question_0":        question,
		"question_0_custom": map[string]any{"type": "string", "title": "Other"},
	}
	if multi {
		properties["question_1"] = map[string]any{"type": "string", "title": "Cache", "oneOf": options}
	}
	return map[string]any{
		"mode":            "form",
		"toolCallId":      "ask1",
		"message":         "Which store?",
		"requestedSchema": map[string]any{"type": "object", "properties": properties},
	}
}

func elicitationForm(t *testing.T, f *fixture, workspace string) sdui.Node {
	t.Helper()
	main := f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		return slices.ContainsFunc(cardsOf(n, "form"), func(c sdui.Node) bool { return c.Props["action"] == "elicitation" })
	})
	forms := cardsOf(main, "form")
	return forms[slices.IndexFunc(forms, func(c sdui.Node) bool { return c.Props["action"] == "elicitation" })]
}

func TestElicitationOptionPick(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"elicitation": askScript(false)}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "go")

	waiting := f.waitStatus(t, workspace, session, "waiting")
	asks := ofKind(f.transcript(t, workspace, session).Entries, "elicitation")
	require.Len(t, asks, 1)
	assert.Equal(t, []string{asks[0].ID}, waiting.Pending)
	require.NotNil(t, waiting.PendingSummary)
	assert.Equal(t, "question", waiting.PendingSummary.Kind)
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool {
		return strings.Contains(string(rawTree(t, n)), `"detail":"↑ asks"`)
	})
	init := f.waitCall(t, "initialize", func(fakeCall) bool { return true })
	assert.Contains(t, string(init.Params), `"elicitation":{"form":{},"url":{}}`)

	form := elicitationForm(t, f, workspace)
	require.Len(t, cardsOf(form, "card"), 1)
	assert.Equal(t, "warning", cardsOf(form, "card")[0].Props["tone"])
	main := f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(cardsOf(n, "composer")) == 1 })
	assert.Equal(t, true, cardsOf(main, "composer")[0].Props["docked"])
	choices := cardsOf(form, "choice")
	require.Len(t, choices, 1)
	assert.Equal(t, "elicitationPick", choices[0].Props["action"])
	picked := choices[0].Props["options"].([]any)[1].(map[string]any)
	assert.Equal(t, "opt+2", picked["shortcut"])
	f.h.Event(t, workspace, "agents.main", choices[0].ID, "elicitationPick", map[string]any{choices[0].ID: "Redis", form.ID + "/f/1": "only as a cache"})

	got := f.waitCall(t, "elicitation_response", func(fakeCall) bool { return true })
	assert.JSONEq(t, `{"action":"accept","content":{"question_0":"Redis","question_0_custom":"only as a cache"}}`, string(got.Params))
	f.waitStatus(t, workspace, session, "done")
}

func TestElicitationFormSubmit(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"elicitation": askScript(true)}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "go")

	form := elicitationForm(t, f, workspace)
	choices := cardsOf(form, "choice")
	require.Len(t, choices, 2)
	assert.Equal(t, "check", choices[0].Props["style"])
	assert.Equal(t, "radio", choices[1].Props["style"])
	assert.NotContains(t, choices[0].Props, "action")
	assert.Equal(t, true, choices[0].Props["open"])
	assert.NotContains(t, choices[1].Props, "open")
	assert.Empty(t, cardsOf(form, "textField"))
	assert.NotContains(t, string(rawTree(t, choices[0])), "shortcut")
	assert.NotContains(t, string(rawTree(t, choices[1])), "shortcut")
	other := choices[0].Props["other"].(map[string]any)
	assert.Equal(t, form.ID+"/f/1", other["id"])
	assert.NotContains(t, choices[1].Props, "other")
	values := map[string]any{choices[0].ID: []any{"Postgres"}, form.ID + "/f/1": "SQLite", choices[1].ID: "Redis"}
	f.h.Event(t, workspace, "agents.main", form.ID, "elicitation", values)

	got := f.waitCall(t, "elicitation_response", func(fakeCall) bool { return true })
	assert.JSONEq(t, `{"action":"accept","content":{"question_0":["Postgres"],"question_0_custom":"SQLite","question_1":"Redis"}}`, string(got.Params))
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		return strings.Contains(string(rawTree(t, n)), "Postgres · SQLite · Redis · Which store?")
	})
}

func TestElicitationSendKey(t *testing.T) {
	t.Parallel()
	onlyChoice := askScript(false)
	delete(onlyChoice["requestedSchema"].(map[string]any)["properties"].(map[string]any), "question_0_custom")
	cases := []struct {
		name   string
		script map[string]any
		key    any
	}{
		{"a pick answers", onlyChoice, nil},
		{"one question with Other", askScript(false), "cmd+return"},
		{"two questions", askScript(true), "cmd+return"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := start(t, map[string]any{"prompt": []map[string]any{{"elicitation": tc.script}}})
			workspace := f.workspace(t, newRepo(t))
			session := f.newSession(t, workspace)
			f.prompt(t, workspace, session, "go")

			form := elicitationForm(t, f, workspace)
			buttons := cardsOf(form, "button")
			send := slices.IndexFunc(buttons, func(b sdui.Node) bool { return b.ID == form.ID+"/submit" })
			require.GreaterOrEqual(t, send, 0)
			assert.Equal(t, tc.key, buttons[send].Props["shortcut"])
			assert.NotContains(t, buttons[slices.IndexFunc(buttons, func(b sdui.Node) bool { return b.ID == form.ID+"/decline" })].Props, "shortcut")
		})
	}
}

func TestElicitationNeedsAnswerReachesBothClients(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"elicitation": askScript(true)}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "go")

	form := elicitationForm(t, f, workspace)
	assert.Equal(t, []any{form.ID + "/f/0", form.ID + "/f/1", form.ID + "/f/2"}, form.Props["needsAny"])
	asks := ofKind(f.transcript(t, workspace, session).Entries, "elicitation")
	require.Len(t, asks, 1)
	assert.True(t, asks[0].Elicitation.NeedsAnswer)
}

func TestElicitationCancelledWithTurn(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"elicitation": askScript(false)}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "go")
	f.waitStatus(t, workspace, session, "waiting")

	require.NoError(t, f.run(t, workspace, "agents.cancel", map[string]any{"session": session}, nil))

	got := f.waitCall(t, "elicitation_response", func(fakeCall) bool { return true })
	assert.JSONEq(t, `{"action":"cancel"}`, string(got.Params))
	f.waitStatus(t, workspace, session, "done")
}

func TestElicitationURLCompletes(t *testing.T) {
	t.Parallel()
	signIn := map[string]any{"mode": "url", "message": "Authenticate with MCP server linear", "url": "https://example.com/auth", "elicitationId": "e1"}
	f := start(t, map[string]any{"prompt": []map[string]any{{"elicitation": signIn, "complete": "e1"}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "go")

	got := f.waitCall(t, "elicitation_response", func(fakeCall) bool { return true })
	assert.JSONEq(t, `{"action":"accept"}`, string(got.Params))
	f.waitStatus(t, workspace, session, "done")
}

func TestElicitationRemoteDecline(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"elicitation": askScript(false)}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "go")
	f.waitStatus(t, workspace, session, "waiting")
	request := ofKind(f.transcript(t, workspace, session).Entries, "elicitation")[0].ID
	params := map[string]any{"id": "agents.elicitation", "workspaceId": workspace, "args": map[string]any{"session": session, "request": request, "action": "accept", "answers": []map[string]any{{"key": "question_0", "value": "Mongo"}}}}

	assert.ErrorContains(t, f.h.PluginCall(t, "remote", "command.run", params), "unknown permission option")
	params["args"] = map[string]any{"session": session, "request": request, "action": "decline"}
	require.NoError(t, f.h.PluginCall(t, "remote", "command.run", params))

	got := f.waitCall(t, "elicitation_response", func(fakeCall) bool { return true })
	assert.JSONEq(t, `{"action":"decline"}`, string(got.Params))
	f.waitResolved(t, agentsapi.Changed{Workspace: workspace, Session: session, Kind: agentsapi.ChangeResolved, Request: request, RequestKind: agentsapi.RequestElicitation})
}

func TestElicitationFreeTextFieldWraps(t *testing.T) {
	t.Parallel()
	script := map[string]any{
		"mode":    "form",
		"message": "Details?",
		"requestedSchema": map[string]any{"type": "object", "properties": map[string]any{
			"reason": map[string]any{"type": "string", "title": "Reason", "description": "Why"},
			"count":  map[string]any{"type": "integer", "title": "Count", "description": "How many"},
		}},
	}
	f := start(t, map[string]any{"prompt": []map[string]any{{"elicitation": script}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "go")

	fields := cardsOf(elicitationForm(t, f, workspace), "textField")
	require.Len(t, fields, 2)
	lines := map[any]any{}
	for _, field := range fields {
		lines[field.Props["placeholder"]] = field.Props["lines"]
	}
	assert.Equal(t, map[any]any{"Why": float64(4), "How many": nil}, lines)

	form := elicitationForm(t, f, workspace)
	reason := fields[slices.IndexFunc(fields, func(n sdui.Node) bool { return n.Props["placeholder"] == "Why" })].ID
	f.h.Event(t, workspace, "agents.main", form.ID, "elicitation", map[string]any{reason: "too noisy\n\nat night"})
	got := f.waitCall(t, "elicitation_response", func(fakeCall) bool { return true })
	assert.Contains(t, string(got.Params), `"reason":"too noisy\n\nat night"`)
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		return strings.Contains(string(rawTree(t, n)), `"too noisy at night · Details?"`)
	})
}

func TestAgentCannotSendAQuizElicitation(t *testing.T) {
	t.Parallel()
	quiz := map[string]any{"mode": "quiz", "message": "Which line?", "quiz": map[string]any{"type": "line", "file": "../../etc/passwd", "lines": []string{"x"}, "key": []int{99}}}
	f := start(t, map[string]any{"prompt": []map[string]any{{"elicitation": quiz}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "go")

	got := f.waitCall(t, "elicitation_response", func(fakeCall) bool { return true })
	assert.JSONEq(t, `{"action":"cancel"}`, string(got.Params))
	f.waitStatus(t, workspace, session, "done")
	assert.Empty(t, ofKind(f.transcript(t, workspace, session).Entries, "elicitation"))
}
