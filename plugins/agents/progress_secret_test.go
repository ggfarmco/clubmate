package main

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/secretmask"
	"clubmate/plugins/agents/internal/masking"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/secretsapi"
)

func TestASecretSplitBetweenChunksDoesNotReachProgress(t *testing.T) {
	t.Parallel()
	const value = "dummy-value-0123456789"
	book := &masking.Book{}
	book.Keep(secretsapi.MaskValues{Values: []secretmask.Value{{Name: "GH_TOKEN", Secret: []byte(value)}}})
	for cut := 1; cut < len(value); cut++ {
		s := newSession(record{ID: "agt_1", Workspace: "w", AgentSessionID: "own", Status: statusRunning}, newEventLog(filepath.Join(t.TempDir(), "log.jsonl")), false, func(string, bool) {})
		s.masks = book
		heard := make(chan agentsapi.Progress, 1)
		s.onProgress = func(p agentsapi.Progress) { heard <- p }
		for _, update := range []map[string]any{
			{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "Now I sign in with `" + value[:cut]}},
			{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": value[cut:] + "`"}},
			{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "Run", "kind": "execute"},
		} {
			raw, err := json.Marshal(map[string]any{"sessionId": "own", "update": update})
			require.NoError(t, err)
			s.update(raw)
		}
		require.Equal(t, "Now I sign in with `‹GH_TOKEN›`", (<-heard).Text, cut)
	}
}
