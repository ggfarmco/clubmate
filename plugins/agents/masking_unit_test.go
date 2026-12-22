package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/secretmask"
	"clubmate/internal/testutil"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/internal/secretsapi"
)

const maskedValue = "dummy-value-0123456789"

func masksOf(pairs ...string) *maskBook {
	var reply secretsapi.MaskValues
	for i := 0; i < len(pairs); i += 2 {
		reply.Values = append(reply.Values, secretmask.Value{Name: pairs[i], Secret: []byte(pairs[i+1])})
	}
	b := &maskBook{}
	b.keepLocked(reply)
	return b
}

func maskedSession(t *testing.T) *session {
	t.Helper()
	s := unitSession(t, record{ID: "agt_1", Workspace: "ws", Agent: "claude", AgentSessionID: "own", Status: statusRunning})
	s.masks = masksOf("GH_TOKEN", maskedValue)
	return s
}

func (s *session) updated(t *testing.T, agentSession string, update map[string]any) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"sessionId": agentSession, "update": update})
	require.NoError(t, err)
	s.update(raw)
}

func (s *session) logged(t *testing.T) string {
	t.Helper()
	s.flushLog()
	raw, err := os.ReadFile(s.log.path)
	require.NoError(t, err)
	return string(raw)
}

func (s *session) shown(t *testing.T) string {
	t.Helper()
	raw, err := json.Marshal(s.view(0))
	require.NoError(t, err)
	return string(raw)
}

func chunk(text string) map[string]any {
	return map[string]any{"sessionUpdate": "agent_message_chunk", "messageId": "m1", "content": map[string]any{"type": "text", "text": text}}
}

func TestEveryLogWritePointMasks(t *testing.T) {
	t.Parallel()
	says := "it is " + maskedValue + "!"
	call := map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "Run " + maskedValue, "kind": "execute", "rawInput": map[string]any{"command": "echo " + maskedValue}}
	for name, do := range map[string]func(s *session){
		"recorded": func(s *session) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.recordLocked(actorUser, kindPrompt, promptPayload{PromptRequest: acp.PromptRequest{Prompt: []acp.ContentBlock{{Type: "text", Text: says}}}})
		},
		"notice":     func(s *session) { s.notice("Title", says) },
		"permission": func(s *session) { s.openPermission(t, says) },
		"tool call":  func(s *session) { s.updated(t, "own", call) },
		"tool output": func(s *session) {
			s.updated(t, "own", call)
			s.updated(t, "own", map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "rawOutput": says, "content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": says}}}})
		},
		"chunk": func(s *session) { s.updated(t, "own", chunk(says)) },
		"compaction chunk": func(s *session) {
			s.updated(t, "own", map[string]any{"sessionUpdate": acp.UpdateCompaction, "compactionId": "k1", "status": "completed"})
			s.updated(t, "own", map[string]any{"sessionUpdate": acp.UpdateCompactionChunk, "compactionId": "k1", "content": map[string]any{"type": "text", "text": says}})
		},
		"gate message": func(s *session) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.gateMsgs = map[string]gateMessage{"c1": {Call: "c1", Groups: []gateFindings{{Head: says}}}}
			s.gateFailedLocked("", json.RawMessage(`{"toolCallId":"c1","status":"failed"}`))
		},
		"call mark": func(s *session) {
			s.updated(t, "own", map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "Run"})
			s.mu.Lock()
			defer s.mu.Unlock()
			s.markCallLocked("", "c1", &gateMark{State: callStateHeld, Reason: says})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := maskedSession(t)
			do(s)
			for _, text := range []string{s.logged(t), s.shown(t)} {
				assert.NotContains(t, text, maskedValue)
				assert.Contains(t, text, "‹GH_TOKEN›")
			}
		})
	}
}

func (s *session) openPermission(t *testing.T, title string) {
	t.Helper()
	params, err := json.Marshal(map[string]any{"sessionId": "own", "toolCall": map[string]any{"toolCallId": "c1", "title": title}, "options": []any{map[string]any{"optionId": "yes", "name": "Yes", "kind": "allow_once"}}})
	require.NoError(t, err)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.openPermissionLocked(&pendingPermission{request: "r1", at: time.Now()}, params)
}

func TestValueSplitAcrossChunksIsMasked(t *testing.T) {
	t.Parallel()
	for cut := 1; cut < len(maskedValue); cut++ {
		s := maskedSession(t)
		s.updated(t, "own", chunk("it is "+maskedValue[:cut]))
		s.updated(t, "own", map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "bg", "status": "in_progress"})
		s.updated(t, "own", chunk(maskedValue[cut:]+", ok"))
		require.NotContains(t, s.logged(t), maskedValue[cut:]+", ok", cut)
		require.Contains(t, s.shown(t), `"it is ‹GH_TOKEN›, ok"`, cut)
	}
}

func TestAHeldStartComesOutByItself(t *testing.T) {
	t.Parallel()
	s := maskedSession(t)
	s.updated(t, "own", chunk("call it dum"))
	testutil.Eventually(t, func() bool { return strings.Contains(s.shown(t), `"call it dum"`) }, 5*time.Second)
	s.updated(t, "own", chunk("my-valuable"))
	s.updated(t, "own", map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "Run"})
	assert.Contains(t, s.shown(t), `"call it dummy-valuable"`)
}

func TestTheHeldStartOfASubagentIsWrittenBeforeItsSessionEnds(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*session){
		"close": func(s *session) { (&app{}).closeSession(t.Context(), s, false) },
		"exit": func(s *session) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.dropProcLocked()
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := maskedSession(t)
			s.updated(t, "sub", chunk("call it "+maskedValue[:12]))
			end(s)
			require.Empty(t, s.streams)
			log := s.logged(t)
			text, closed := strings.Index(log, maskedValue[:12]), strings.Index(log, `"kind":"session/close"`)
			require.Positive(t, text)
			assert.True(t, closed < 0 || text < closed, log)
		})
	}
}

func TestIdsAndPathsAreNotMasked(t *testing.T) {
	t.Parallel()
	b := masksOf("MODE", "acceptEdits", "DIR", "/work/project")
	for kind, raw := range map[string]string{
		kindUpdate:     `{"sessionUpdate":"tool_call","toolCallId":"acceptEdits","kind":"acceptEdits","status":"acceptEdits","locations":[{"path":"/work/project"}]}`,
		kindPermission: `{"id":"acceptEdits","params":{"options":[{"optionId":"acceptEdits","kind":"acceptEdits"}]}}`,
		kindSetConfig:  `{"configId":"mode","value":"acceptEdits","configOptions":[{"id":"mode","currentValue":"acceptEdits"}]}`,
		kindSetMode:    `{"modeId":"acceptEdits"}`,
	} {
		got, names := b.payload(kind, json.RawMessage(raw))
		assert.Equal(t, raw, string(got))
		assert.Empty(t, names)
	}
	got, names := b.payload(kindUpdate, json.RawMessage(`{"toolCallId":"acceptEdits", "rawInput":{"id":"acceptEdits","/work/project":[{"path":"a \"/work/project\""}]}}`))
	assert.JSONEq(t, `{"toolCallId":"acceptEdits","rawInput":{"id":"‹MODE›","‹DIR›":[{"path":"a \"‹DIR›\""}]}}`, string(got))
	assert.Equal(t, []string{"DIR", "MODE"}, names)
}

func TestAQueuedPromptIsStoredMasked(t *testing.T) {
	t.Parallel()
	s := maskedSession(t)
	leaks := make(chan string, 4)
	s.leaked = func(surface string, names []string) { leaks <- surface + " " + strings.Join(names, ",") }
	s.mu.Lock()
	s.enqueueLocked(promptArgs{
		Text:        strings.Repeat("x", queueSpillBytes) + maskedValue,
		Lead:        "lead " + maskedValue,
		User:        true,
		Attachments: []attachment{{Kind: "selection", Text: maskedValue}},
		Review:      &reviewSent{ID: "rv", Note: maskedValue},
		Message:     &gateMessage{Call: "c1", Tail: maskedValue},
	})
	queue := s.storedQueueLocked()
	s.mu.Unlock()
	dir := t.TempDir()

	spilled, err := spillQueue(dir, "agt_1", queue)
	require.NoError(t, err)
	require.True(t, spilled)
	raw, err := os.ReadFile(queueSpillPath(dir, "agt_1"))
	require.NoError(t, err)
	assert.NotContains(t, string(raw), maskedValue)
	assert.Equal(t, 5, strings.Count(string(raw), "‹GH_TOKEN›"))
	assert.Equal(t, secretsapi.SurfaceMessage+" GH_TOKEN", <-leaks)
}

func TestACopiedLogIsMasked(t *testing.T) {
	t.Parallel()
	line := func(agent, update, text string) string {
		raw, err := json.Marshal(map[string]any{"seq": 1, "turn": 1, "kind": kindUpdate, "agentSession": agent, "payload": map[string]any{"sessionUpdate": update, "messageId": "m1", "content": map[string]any{"type": "text", "text": text}}})
		require.NoError(t, err)
		return string(raw) + "\n"
	}
	plain := `{"seq":2,  "kind":"checkpoint","payload":{"sha":"abc"}}` + "\n"
	torn := `{"seq":3,"payload":"` + maskedValue + "\n"
	log := line("", "agent_message_chunk", "it is "+maskedValue[:9]) + line("sub", "agent_message_chunk", "other") + line("", "agent_message_chunk", maskedValue[9:]+", ok") + plain + torn
	var out bytes.Buffer

	require.NoError(t, maskLog(masksOf("GH_TOKEN", maskedValue), strings.NewReader(log), &out))

	lines := strings.SplitAfter(out.String(), "\n")
	require.Len(t, lines, 6)
	assert.JSONEq(t, line("", "agent_message_chunk", "it is ‹GH_TOKEN›, ok"), sortedKeys(t, lines[0]))
	assert.Equal(t, line("sub", "agent_message_chunk", "other"), lines[1])
	assert.JSONEq(t, line("", "agent_message_chunk", ""), sortedKeys(t, lines[2]))
	assert.Equal(t, plain, lines[3])
	assert.Equal(t, `{"seq":3,"payload":"‹GH_TOKEN›`+"\n", lines[4])

	out.Reset()
	require.NoError(t, maskLog(masksOf("OTHER", "another-dummy-value"), strings.NewReader(log), &out))
	assert.Equal(t, log, out.String())
}

func sortedKeys(t *testing.T, line string) string {
	t.Helper()
	var fields map[string]any
	require.NoError(t, json.Unmarshal([]byte(line), &fields))
	raw, err := json.Marshal(fields)
	require.NoError(t, err)
	return string(raw)
}

func BenchmarkMaskPayload(b *testing.B) {
	var pairs []string
	for i := range 50 {
		name := "NAME_" + strings.Repeat("x", i)
		pairs = append(pairs, name, "dummy-"+name+"-0123456789")
	}
	book := masksOf(pairs...)
	raw, err := json.Marshal(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "rawOutput": strings.Repeat("a line of \"dummy\" output with\ttabs\n", 30000)})
	require.NoError(b, err)
	b.SetBytes(int64(len(raw)))
	for b.Loop() {
		book.payload(kindUpdate, raw)
	}
}

func TestAPromptAfterARestartWaitsForTheMasks(t *testing.T) {
	b := &maskBook{}
	b.open()
	args := promptArgs{Text: "use dummy-0123456789"}
	done := make(chan []string)
	assert.Empty(t, b.prompt(&promptArgs{Text: "queued under a lock"}))
	go func() {
		b.wait()
		done <- b.prompt(&args)
	}()
	b.set.Store(masksOf("GH_TOKEN", "dummy-0123456789").set.Load())
	b.settle()
	assert.Equal(t, []string{"GH_TOKEN"}, <-done)
	assert.Equal(t, "use ‹GH_TOKEN›", args.Text)
}
