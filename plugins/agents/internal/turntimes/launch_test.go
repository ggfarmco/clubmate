package turntimes_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/internal/turntimes"
)

func replay(t *testing.T, name string) *script {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name+".jsonl"))
	require.NoError(t, err)
	s := newScript(t, "claude")
	for line := range strings.Lines(string(raw)) {
		s.off += int64(len(line))
		s.keep(s.meter.Take([]byte(line), s.off))
	}
	require.Len(t, s.rows, 1)
	assert.Equal(t, s.rows[0].To.Sub(s.rows[0].From).Milliseconds(), sum(s.rows[0].Parts))
	return s
}

func (s *script) launch(sec float64, id string, extra ...obj) {
	s.update(sec, obj{"sessionUpdate": "subagent_update", "sessionId": id, "title": "Task", "state": obj{"state": "running"}}, extra...)
}

func (s *script) idle(sec float64, id, reason string, extra ...obj) {
	s.update(sec, obj{"sessionUpdate": "subagent_update", "sessionId": id, "state": obj{"state": "idle", "stopReason": reason}}, extra...)
}

func (s *script) reply(sec float64, id string, extra ...obj) {
	s.update(sec, obj{"sessionUpdate": "session_message", "messageId": "m", "senderSessionId": id, "content": []obj{{"type": "text", "text": strings.Repeat("x", 22)}}}, extra...)
}

func (s *script) says(sec float64) {
	s.update(sec, obj{"sessionUpdate": "agent_message_chunk", "content": obj{"type": "text", "text": "x"}})
}

func (s *script) used(sec float64) {
	s.update(sec, obj{"sessionUpdate": "usage_update", "used": 1})
}

func TestRealSubagentsAreAgentCalls(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		runs   []int64
		parts  turntimes.Parts
		behind int
		tokens int64
	}{
		"agent_parallel":         {runs: []int64{10_263, 11_202}, parts: turntimes.Parts{Tools: 17_426, Model: 11_706}, tokens: 20},
		"agent_behind_same_turn": {runs: []int64{107_922}, parts: turntimes.Parts{Tools: 145_678, Model: 49_545}, behind: 1, tokens: 10},
		"agent_behind_next_turn": {runs: []int64{289_206}, parts: turntimes.Parts{Tools: 4_968, Model: 104_121}, behind: 1, tokens: 20},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			row := replay(t, name).rows[0]
			agent := toolOf(t, row.Tools, "Agent")
			assert.Equal(t, c.runs, agent.Exact)
			assert.Equal(t, c.parts, row.Parts)
			assert.Equal(t, c.behind, agent.Background)
			assert.Equal(t, c.tokens, agent.Tokens)
			assert.Zero(t, agent.Cut+agent.Failed)
			assert.True(t, strings.HasPrefix(agent.Top.Call, "sub-"), "the chat knows an Agent call by its subagent")
			assert.NotEmpty(t, row.Inner)
		})
	}
}

func TestSubagentTimeGoesToOnePart(t *testing.T) {
	t.Parallel()
	sub := obj{"agentSession": "sub-1"}
	for name, c := range map[string]struct {
		lines func(s *script)
		run   int64
		parts turntimes.Parts
	}{
		"a call beside it keeps its own time": {lines: func(s *script) {
			s.launch(0, "sub-1")
			s.call(0, "b", "Bash")
			s.input(1, "b", obj{"command": "ls"})
			s.used(1)
			s.result(5, "b", "completed")
			s.idle(10, "sub-1", "end_turn")
		}, run: 10_000, parts: turntimes.Parts{Tools: 10_000, Model: 10_000}},
		"behind, and over before the agent's next words": {lines: func(s *script) {
			s.launch(0, "sub-1")
			s.reply(0.05, "sub-1")
			s.idle(6, "sub-1", "end_turn")
			s.says(10)
		}, run: 6_000, parts: turntimes.Parts{Model: 20_000}},
		"behind, the agent waits for a child session": {lines: func(s *script) {
			s.launch(0, "sub-1")
			s.reply(0.05, "sub-1")
			s.tool(1, 9, "w", "mcp__clubmate__agents_wait")
			s.idle(12, "sub-1", "end_turn")
		}, run: 12_000, parts: turntimes.Parts{Child: 8_000, Model: 12_000}},
		"it asks for a permission": {lines: func(s *script) {
			s.launch(0, "sub-1")
			s.call(1, "i", "Bash", sub)
			s.input(1, "i", obj{"command": "ls"}, sub)
			s.line(2, "session/request_permission", obj{"id": "p", "params": obj{"sessionId": "sub-1", "toolCall": obj{"toolCallId": "i"}}})
			s.line(8, "permission", obj{"request": "p"})
			s.result(9, "i", "completed", sub)
			s.idle(10, "sub-1", "end_turn")
		}, run: 4_000, parts: turntimes.Parts{Tools: 4_000, User: 6_000, Model: 10_000}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newScript(t, "claude")
			s.prompt(0, "go")
			c.lines(s)
			s.end(20)
			assert.Equal(t, []int64{c.run}, toolOf(t, s.rows[0].Tools, "Agent").Exact)
			assert.Equal(t, c.parts, s.rows[0].Parts)
			for _, x := range s.rows[0].Tools {
				if x.Name == "ls" {
					assert.Equal(t, []int64{4_000}, x.Estimated)
				}
			}
		})
	}
}

func TestSubagentOutlivesItsTurn(t *testing.T) {
	t.Parallel()
	sub := obj{"agentSession": "sub-1"}
	s := newScript(t, "claude")
	s.prompt(0, "go")
	s.launch(1, "sub-1")
	s.reply(1.05, "sub-1")
	s.says(3)
	s.end(4)
	assert.Equal(t, 1, toolOf(t, s.rows[0].Tools, "Agent").Cut)
	s.prompt(5, "more")
	s.launch(6, "nested", sub)
	s.idle(7, "nested", "end_turn", sub)
	s.end(8)
	s.prompt(8, "and more")
	s.end(8.5)
	s.meter.Trim()
	s.idle(9, "sub-1", "error")

	require.Len(t, s.rows, 3)
	agent := toolOf(t, s.rows[0].Tools, "Agent")
	assert.Equal(t, []int64{8_000}, agent.Exact)
	assert.Equal(t, 1, agent.Failed)
	assert.Zero(t, agent.Cut)
	assert.Equal(t, []int64{1_000}, toolOf(t, s.rows[0].Inner, "Agent").Exact, "a call inside belongs to the turn that started the subagent")
	assert.Empty(t, s.rows[1].Tools)
	assert.Empty(t, s.rows[1].Inner)
	assert.Equal(t, turntimes.Parts{Tools: 1_000, Model: 3_000}, s.rows[0].Parts)
}

func TestAgentGoesOnWithASubagentFirst(t *testing.T) {
	t.Parallel()
	s := newScript(t, "claude")
	s.prompt(0, "go")
	s.end(4)
	s.launch(10, "sub-1")
	s.idle(14, "sub-1", "end_turn")
	s.update(15, obj{"sessionUpdate": "usage_update", "used": 1, "cost": obj{"amount": 1}})
	require.Len(t, s.rows, 2)
	assert.True(t, s.rows[1].Own)
	assert.Equal(t, turntimes.Parts{Tools: 4_000, Model: 1_000}, s.rows[1].Parts)
}

func TestLateNewsOfAnUnknownSubagentIsNoCall(t *testing.T) {
	t.Parallel()
	last := newScript(t, "claude")
	last.prompt(0, "go")
	last.launch(1, "sub-1")
	last.launch(1, "sub-2")
	last.end(4)

	s := newScript(t, "claude")
	s.meter = turntimes.NewMeter("claude", &last.rows[0])
	s.update(6, obj{"sessionUpdate": "subagent_update", "sessionId": "sub-1", "cwd": "/w"})
	s.idle(7, "sub-1", "end_turn")
	s.update(8, obj{"sessionUpdate": "usage_update", "used": 1, "cost": obj{"amount": 1}})
	assert.Empty(t, s.rows, "no turn of the agent's own begins")
	s.prompt(10, "more")
	s.idle(11, "sub-2", "end_turn")
	s.end(25)
	require.Len(t, s.rows, 1)
	assert.Empty(t, s.rows[0].Tools)
	assert.Equal(t, turntimes.Parts{Model: 15_000}, s.rows[0].Parts)
}
