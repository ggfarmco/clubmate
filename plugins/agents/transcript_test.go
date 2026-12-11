package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
