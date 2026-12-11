package main_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
