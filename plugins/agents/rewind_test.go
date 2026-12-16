package main_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/plugins/internal/agentsapi"
)

func cursorStep(match, id string) map[string]any {
	return map[string]any{"match": match, "update": map[string]any{"sessionUpdate": "cursor_update", "cursorId": "before:" + id, "capabilities": map[string]any{"rewind": map[string]any{}}}}
}

func TestRewindDropsTheTurnAndLaterOnesAndSurvivesARestart(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true, "prompt": []map[string]any{
		cursorStep("two", "u2"),
		cursorStep("three", "u3"),
		{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "ok"}}},
	}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	for i, text := range []string{"one", "two", "three"} {
		f.prompt(t, workspace, session, text)
		f.waitTurns(t, session, func(turns []agentsapi.Turn) bool { return len(turns) == i+1 })
	}
	rewindable := map[string]bool{}
	for _, en := range ofKind(f.transcript(t, workspace, session).Entries, "user") {
		rewindable[en.Text] = en.Rewind
	}
	assert.Equal(t, map[string]bool{"one": false, "two": true, "three": true}, rewindable)
	assert.ErrorContains(t, f.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "agents.rewind", "workspaceId": workspace, "args": map[string]any{"session": session, "turn": 2}, "caller": session}, nil), "only the user presses this")
	assert.ErrorContains(t, f.run(t, workspace, "agents.rewind", map[string]any{"session": session, "turn": 1}, nil), "has no rewind point")

	var before struct {
		Cursor string `json:"cursor"`
	}
	require.NoError(t, f.run(t, workspace, "agents.transcript", map[string]any{"session": session}, &before))
	var reply struct {
		Text string `json:"text"`
	}
	require.NoError(t, f.run(t, workspace, "agents.rewind", map[string]any{"session": session, "turn": 2}, &reply))

	assert.Equal(t, "two", reply.Text)
	var req struct {
		CursorID string `json:"cursorId"`
	}
	require.NoError(t, json.Unmarshal(f.calls(t, "session/rewind")[0].Params, &req))
	assert.Equal(t, "before:u2", req.CursorID)
	testutil.Eventually(t, func() bool {
		tr := f.transcript(t, workspace, session)
		return len(tr.Entries) == 2 && tr.Entries[0].Text == "one" && tr.Entries[1].Text == "ok"
	}, wait)
	assert.Equal(t, "two", f.session(t, workspace, session).ComposerDraft.Text)
	var since struct {
		Delta   bool    `json:"delta"`
		Entries []entry `json:"entries"`
	}
	require.NoError(t, f.run(t, workspace, "agents.transcript", map[string]any{"session": session, "since": before.Cursor}, &since))
	assert.False(t, since.Delta)
	assert.Len(t, since.Entries, 2)
	f.restartPlugin(t, workspace)
	assert.Equal(t, []string{"one"}, userTexts(t, f, workspace, session))
}
