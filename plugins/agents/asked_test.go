package main_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/plugins/internal/agentsapi"
)

func (f *fixture) asked(t *testing.T, workspace string, args map[string]any) agentsapi.Asked {
	t.Helper()
	var out agentsapi.Asked
	require.NoError(t, f.asFactory(t, workspace, "agents.asked", args, &out))
	return out
}

func TestTheAnswerToAQuestionIsReadFromTheLog(t *testing.T) {
	t.Parallel()
	hold, busy := filepath.Join(t.TempDir(), "hold"), filepath.Join(t.TempDir(), "busy")
	f := startEnv(t, nil, map[string]any{"resume": true, "prompt": []map[string]any{
		{"match": "card", "elicitation": askForm()},
		{"match": "card", "elicitation": askForm()},
		{"match": "slow", "wait": hold},
		{"match": "busy", "wait": busy},
		{"match": "words", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "messageId": "m1", "content": map[string]any{"type": "text", "text": "I read it.\n\nWhich store do you want?"}}},
	}},
		testutil.BuildPluginDir(t, "clubmate/plugins/cron", "plugins/cron/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/triggers", "plugins/triggers/plugin.json"))
	ws := f.workspace(t, newRepo(t))
	session := f.cardSession(t, ws, "card")
	f.waitStatus(t, ws, session, "waiting")
	request := f.session(t, ws, session).Pending[0]
	ask := map[string]any{"session": session, "request": request}
	assert.Equal(t, agentsapi.AskedOpen, f.asked(t, ws, ask).State)

	other := f.newSession(t, ws)
	require.ErrorContains(t, f.runAs(t, ws, other, "agents.asked", ask, nil), "unknown command")
	require.ErrorContains(t, f.run(t, ws, "agents.asked", ask, nil), "only the factory")
	require.ErrorContains(t, f.h.PluginCall(t, "factory", "command.run", map[string]any{"id": "agents.asked", "workspaceId": ws, "args": ask, "caller": other}), "only the factory")

	require.NoError(t, f.asFactory(t, ws, "agents.elicitation", map[string]any{"session": session, "request": request, "action": "accept", "answers": []map[string]string{{"key": "question_0", "value": "Redis"}}}, nil))
	require.NoError(t, f.asFactory(t, ws, "agents.close", map[string]any{"session": session}, nil))
	want := []agentsapi.AskedField{{Title: "Store", Values: []string{"Redis"}}}
	testutil.Eventually(t, func() bool { return f.asked(t, ws, ask).State != agentsapi.AskedOpen }, wait)
	assert.Equal(t, want, f.asked(t, ws, ask).Fields)

	second := f.cardSession(t, ws, "card")
	f.waitStatus(t, ws, second, "waiting")
	cancelled := map[string]any{"session": second, "request": f.session(t, ws, second).Pending[0]}
	require.NoError(t, f.asFactory(t, ws, "agents.elicitation", map[string]any{"session": second, "request": cancelled["request"], "action": "cancel"}, nil))
	testutil.Eventually(t, func() bool { return f.asked(t, ws, cancelled).State == agentsapi.AskedClosed }, wait)

	words := f.cardSession(t, ws, "words")
	f.waitRecord(t, ws, words, "a question", func(r record) bool { return r.NeedsYou })
	turn := map[string]any{"session": words, "turn": f.askRow(t, ws, words).Turns}
	assert.Equal(t, agentsapi.AskedOpen, f.asked(t, ws, turn).State)
	require.NoError(t, f.asFactory(t, ws, "agents.answer", map[string]any{"session": words, "text": "slow: take Redis"}, nil))
	testutil.Eventually(t, func() bool { return f.asked(t, ws, turn).State != agentsapi.AskedOpen }, wait)
	assert.Equal(t, "slow: take Redis", f.asked(t, ws, turn).Text)
	write(t, hold, "")
	f.waitStatus(t, ws, words, "done")

	woken := f.cardSession(t, ws, "words")
	f.waitRecord(t, ws, woken, "a question", func(r record) bool { return r.NeedsYou })
	wake := map[string]any{"session": woken, "turn": 1}
	require.NoError(t, f.asFactory(t, ws, "agents.prompt", map[string]any{"session": woken, "text": "a busy wake"}, nil))
	testutil.Eventually(t, func() bool { return f.asked(t, ws, wake).State == agentsapi.AskedClosed }, wait)
	require.NoError(t, f.asFactory(t, ws, "agents.answer", map[string]any{"session": woken, "text": "behind the wake"}, nil))
	assert.Equal(t, agentsapi.AskedOpen, f.asked(t, ws, wake).State)
	write(t, busy, "")
	testutil.Eventually(t, func() bool { return f.asked(t, ws, wake).State != agentsapi.AskedOpen }, wait)

	chat := f.cardSession(t, ws, "words")
	f.waitRecord(t, ws, chat, "a question", func(r record) bool { return r.NeedsYou })
	f.prompt(t, ws, chat, "in the chat")
	mine := map[string]any{"session": chat, "turn": 1}
	testutil.Eventually(t, func() bool { return f.asked(t, ws, mine).State != agentsapi.AskedOpen }, wait)

	f.restartPlugin(t, ws)
	assert.Equal(t, want, f.asked(t, ws, ask).Fields)
	assert.Equal(t, agentsapi.AskedClosed, f.asked(t, ws, cancelled).State)
	assert.Equal(t, "behind the wake", f.asked(t, ws, wake).Text)
	assert.Equal(t, "slow: take Redis", f.asked(t, ws, turn).Text)
	assert.Equal(t, "in the chat", f.asked(t, ws, mine).Text)
	assert.Equal(t, agentsapi.AskedGone, f.asked(t, ws, map[string]any{"session": "agt_none", "turn": 1}).State)
}
