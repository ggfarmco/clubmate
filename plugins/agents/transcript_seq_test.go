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

const (
	seqPrompt     = `{"turn":1,"seq":1,"kind":"session/prompt","payload":{"prompt":[{"type":"text","text":"go"}]}}`
	seqToolOpen   = `{"turn":1,"seq":2,"kind":"session/update","payload":{"sessionUpdate":"tool_call","toolCallId":"t1","title":"Read","status":"in_progress"}}`
	seqAgentReply = `{"turn":1,"seq":3,"kind":"session/update","payload":{"sessionUpdate":"agent_message_chunk","messageId":"m1","content":{"type":"text","text":"Shipped. About Lists: your pick. Then rest."}}}`
	seqToolDone   = `{"turn":1,"seq":4,"kind":"session/update","payload":{"sessionUpdate":"tool_call","toolCallId":"t2","title":"Edit","status":"completed"}}`
)

func seqSession(t *testing.T, lines ...string) (*session, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	require.NoError(t, os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600))
	return openSeq(t, path), path
}

func openSeq(t *testing.T, path string) *session {
	t.Helper()
	log := newEventLog(path)
	t.Cleanup(log.Close)
	return newSession(record{ID: "s"}, log, false, func(string, bool) {})
}

func restarted(t *testing.T, s *session, path string) *session {
	t.Helper()
	s.log.Close()
	return openSeq(t, path)
}

func entryJSON(t *testing.T, v transcriptView) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, en := range v.Entries {
		raw, err := json.Marshal(en)
		require.NoError(t, err)
		out[en.Kind+"/"+en.ID] = string(raw)
	}
	return out
}

func foreign(t *testing.T, v transcriptView) cursor {
	t.Helper()
	pos, _, ok := parseCursor(v.Cursor)
	require.True(t, ok)
	pos.minor = 0
	return pos
}

func record1(s *session, kind string, payload any) {
	s.mu.Lock()
	s.recordLocked(actorClubmate, kind, payload)
	s.mu.Unlock()
}

func TestACursorOutlivesARestart(t *testing.T) {
	t.Parallel()
	s, path := seqSession(t, seqPrompt, seqToolOpen, seqAgentReply)
	s.update(json.RawMessage(`{"update":{"sessionUpdate":"tool_call_update","toolCallId":"t1","status":"completed"}}`))
	record1(s, kindTurnEnd, turnEndPayload{StopReason: "end_turn"})
	before := s.view(0)
	require.Len(t, before.Entries, 3)

	next := restarted(t, s, path)
	since := foreign(t, before)
	assert.Empty(t, next.viewSince(0, &since, nil).Entries)
	assert.Equal(t, before.headerRev(), next.view(0).headerRev())

	next.update(json.RawMessage(`{"update":{"sessionUpdate":"agent_message_chunk","messageId":"m2","content":{"type":"text","text":"more"}}}`))
	delta := next.viewSince(0, &since, nil)
	assert.True(t, delta.Delta)
	assert.Equal(t, []string{"agent/m2"}, slicesKeys(entryJSON(t, delta)))
}

func slicesKeys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
