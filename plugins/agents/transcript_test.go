package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

func TestViewSinceReturnsOnlyEntriesChangedAfterTheCursor(t *testing.T) {
	t.Parallel()
	lines := []string{
		`{"turn":1,"kind":"session/prompt","payload":{"prompt":[{"type":"text","text":"go"}]}}`,
		`{"turn":1,"kind":"session/update","payload":{"sessionUpdate":"tool_call","toolCallId":"t1","title":"Read","status":"pending"}}`,
	}
	path := filepath.Join(t.TempDir(), "s.jsonl")
	require.NoError(t, os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600))
	s := newSession(record{}, newEventLog(path), false, func(string, bool) {})
	ids := func(v transcriptView) []string {
		var out []string
		for _, en := range v.Entries {
			out = append(out, en.Kind+"/"+en.ID)
		}
		return out
	}
	since := func(v transcriptView) *cursor {
		pos, _, ok := parseCursor(v.Cursor)
		require.True(t, ok)
		return &pos
	}

	full := s.view(0)
	require.Len(t, full.Entries, 2)
	assert.Empty(t, ids(s.viewSince(0, since(full), nil)))

	s.update(json.RawMessage(`{"update":{"sessionUpdate":"tool_call_update","toolCallId":"t1","title":"Read a.go"}}`))
	s.update(json.RawMessage(`{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"ok"}}}`))
	changed := s.viewSince(0, since(full), nil)
	assert.Equal(t, []string{"tool/t1", "agent/agent-1"}, ids(changed))

	s.mu.Lock()
	s.running = true
	s.mu.Unlock()
	reopened := s.viewSince(0, since(changed), nil)
	assert.Equal(t, []string{"tool/t1"}, ids(reopened))
	assert.JSONEq(t, `"pending"`, string(reopened.Entries[0].Tool["status"]))
}

func TestAToolTitledLikeOpenItemsStaysVisible(t *testing.T) {
	t.Parallel()
	raw := func(v string) json.RawMessage { return json.RawMessage(`"` + v + `"`) }

	assert.False(t, hiddenTool(map[string]json.RawMessage{"name": raw("Bash"), "kind": raw("execute"), "title": raw(openItemsTool), "status": raw("completed")}))
	assert.False(t, hiddenTool(map[string]json.RawMessage{"title": raw(openItemsTool), "status": raw("completed")}))
}

func TestAThoughtLastsFromTheAgentsPreviousStep(t *testing.T) {
	t.Parallel()
	line := func(turn int, at, kind, payload string) string {
		return fmt.Sprintf(`{"turn":%d,"ts":"2026-12-22T%sZ","kind":%q,"payload":%s}`, turn, at, kind, payload)
	}
	update := func(at, payload string) string { return line(1, at, "session/update", payload) }
	thought := func(at, id string) string {
		return update(at, `{"sessionUpdate":"agent_thought_chunk","messageId":"`+id+`","content":{"type":"text","text":"hm"}}`)
	}
	message := func(at, id string) string {
		return update(at, `{"sessionUpdate":"agent_message_chunk","messageId":"`+id+`","content":{"type":"text","text":"ok"}}`)
	}
	lines := []string{
		line(1, "10:00:00", "session/prompt", `{"prompt":[{"type":"text","text":"go"}]}`),
		thought("10:00:08", "afterPrompt"),
		update("10:00:08", `{"sessionUpdate":"tool_call","toolCallId":"t1","title":"Test","status":"pending"}`),
		update("10:01:08", `{"sessionUpdate":"tool_call_update","toolCallId":"t1","status":"completed"}`),
		update("10:01:09", `{"sessionUpdate":"usage_update","used":1,"size":2}`),
		thought("10:01:13", "afterTool"),
		message("10:01:13", "reply"),
		update("10:05:00", `{"sessionUpdate":"session_message"}`),
		thought("10:05:04", "afterWake"),
		message("10:05:04", "woke"),
		update("10:05:05", `{"sessionUpdate":"usage_update","used":1,"size":2,"cost":{"amount":1,"currency":"USD"}}`),
		thought("10:30:00", "afterRun"),
		message("10:30:02", "done"),
		line(1, "10:30:03", "turn_end", `{"stopReason":"end_turn"}`),
		thought("11:00:00", "afterIdle"),
		message("11:00:03", "later"),
	}
	path := filepath.Join(t.TempDir(), "s.jsonl")
	require.NoError(t, os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600))
	s := newSession(record{}, newEventLog(path), false, func(string, bool) {})

	seconds := map[string]any{}
	var walk func(sdui.Node)
	walk = func(n sdui.Node) {
		if v, ok := n.Props["seconds"]; ok {
			seconds[n.ID] = v
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	view := s.view(0)
	walk(transcript(screen{View: view}))

	assert.Equal(t, map[string]any{"/msg/thought/afterPrompt": 8, "/msg/thought/afterTool": 5, "/msg/thought/afterWake": 4, "/msg/thought/afterRun": 2, "/msg/thought/afterIdle": 3}, seconds)
	sent, err := json.Marshal(view.Entries)
	require.NoError(t, err)
	assert.Contains(t, string(sent), `"since":"2026-12-22T10:01:08Z"`)
}
