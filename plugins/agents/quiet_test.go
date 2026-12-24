package main_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/plugins/internal/agentsapi"
)

func quietScript() map[string]any {
	steps := callSteps("", "", "listed", "mcp__clubmate__factory_card", map[string]any{"card": "1"}, false)
	for _, tool := range []string{"notify_post", "factory_thread_post", "agents_new"} {
		steps = append(steps, callSteps("", "", tool, "mcp__clubmate__"+tool, map[string]any{"text": "hi"}, false)...)
	}
	steps = append(steps, bashSteps("", "shell", "touch note.txt", false)...)
	steps = append(steps,
		map[string]any{"elicitation": askForm()},
		map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "Shall I go on?"}}})
	return discussScript(steps)
}

func TestQuietSessionReachesNobody(t *testing.T) {
	t.Parallel()
	f := start(t, quietScript())
	workspace := f.workspace(t, newRepo(t))
	var out child
	card := agentsapi.Card{Board: "fb_1", ID: "fd_1", Title: "Retro", Quiet: true}
	require.NoError(t, f.asFactory(t, workspace, "agents.new", map[string]any{"card": card, "title": "Retro", "prompt": "Name your problems"}, &out))
	f.waitStatus(t, workspace, out.Session, "done")

	var picked []string
	for _, c := range f.calls(t, "permission_response") {
		var res struct {
			Outcome struct {
				OptionID string `json:"optionId"`
			} `json:"outcome"`
		}
		require.NoError(t, json.Unmarshal(c.Params, &res))
		picked = append(picked, res.Outcome.OptionID)
	}
	assert.Equal(t, []string{"allow", "deny", "deny", "deny", "deny"}, picked)
	declined := f.calls(t, "elicitation_response")
	require.Len(t, declined, 1)
	assert.JSONEq(t, `{"action":"decline"}`, string(declined[0].Params))

	row := f.askRow(t, workspace, out.Session)
	assert.False(t, row.NeedsYou)
	assert.False(t, row.Asks)
	assert.Empty(t, testutil.WaitEvents(t, f.h.Bus, "notify.posted", func([]bus.Event) bool { return true }))
}
