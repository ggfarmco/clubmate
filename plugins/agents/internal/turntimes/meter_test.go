package turntimes_test

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/internal/claudectx"
	"clubmate/plugins/agents/internal/turntimes"
)

var start = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

type obj = map[string]any

type script struct {
	t     *testing.T
	meter *turntimes.Meter
	agent string
	turn  int
	seq   int64
	off   int64
	rows  []turntimes.Row
}

func newScript(t *testing.T, agent string) *script {
	return &script{t: t, meter: turntimes.NewMeter(agent, nil), agent: agent}
}

func (s *script) line(sec float64, kind string, payload obj, extra ...obj) {
	s.t.Helper()
	s.seq++
	e := obj{"workspace": "ws", "worktree": "/w", "session": "agt_1", "turn": s.turn, "seq": s.seq, "actor": "agent:" + s.agent, "ts": at(sec), "kind": kind, "payload": payload}
	raw := make([]string, 0, len(e)+1)
	for _, k := range []string{"workspace", "worktree", "session", "turn", "seq", "actor", "ts", "kind", "payload"} {
		v, err := json.Marshal(e[k])
		require.NoError(s.t, err)
		raw = append(raw, `"`+k+`":`+string(v))
	}
	for _, x := range extra {
		for k, v := range x {
			val, err := json.Marshal(v)
			require.NoError(s.t, err)
			raw = append(raw, `"`+k+`":`+string(val))
		}
	}
	line := "{" + strings.Join(raw, ",") + "}\n"
	s.off += int64(len(line))
	s.keep(s.meter.Take([]byte(line), s.off))
}

func (s *script) keep(rows []turntimes.Row) {
	for _, r := range rows {
		i := slices.IndexFunc(s.rows, func(x turntimes.Row) bool { return x.ID == r.ID })
		if i < 0 {
			s.rows = append(s.rows, r)
			continue
		}
		s.rows[i] = r
	}
}

func (s *script) prompt(sec float64, text string) {
	s.turn++
	s.line(sec, "session/prompt", obj{"sessionId": "claude-1", "prompt": []obj{{"type": "text", "text": text}}})
}

func (s *script) update(sec float64, u obj, extra ...obj) { s.line(sec, "session/update", u, extra...) }

func (s *script) call(sec float64, id, name string, extra ...obj) {
	s.update(sec, obj{"sessionUpdate": "tool_call", "toolCallId": id, "status": "pending", "rawInput": obj{}, "kind": "execute", "_meta": obj{"claudeCode": obj{"toolName": name}}}, extra...)
}

func (s *script) input(sec float64, id string, in obj, extra ...obj) {
	s.update(sec, obj{"sessionUpdate": "tool_call_update", "toolCallId": id, "rawInput": in}, extra...)
}

func (s *script) result(sec float64, id, status string, extra ...obj) {
	s.update(sec, obj{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": status, "rawOutput": "ok"}, extra...)
}

func (s *script) tool(from, to float64, id, name string) {
	s.call(from, id, name)
	s.result(to, id, "completed")
}

func (s *script) ran(sec float64, id string, ms int64) {
	s.line(sec, "call_ran", obj{"call": id, "ms": ms})
}

func (s *script) wait(sec float64, id, kind string, from, to float64) {
	s.line(sec, "call_wait", obj{"call": id, "for": kind, "from": at(from), "to": at(to)})
}

func (s *script) end(sec float64) { s.line(sec, "turn_end", obj{"stopReason": "end_turn"}) }

func at(sec float64) time.Time {
	return start.Add(time.Duration(sec * float64(time.Second)))
}

func toolOf(t *testing.T, tools []turntimes.Tool, name string) turntimes.Tool {
	t.Helper()
	i := slices.IndexFunc(tools, func(x turntimes.Tool) bool { return x.Name == name })
	require.GreaterOrEqual(t, i, 0, "no tool %s", name)
	return tools[i]
}

func sum(p turntimes.Parts) int64 {
	return p.Tools + p.User + p.Slot + p.Gate + p.Child + p.Checks + p.Unknown + p.Model
}

func TestTurnPartsAddUpToTheTurn(t *testing.T) {
	t.Parallel()
	s := newScript(t, "claude")
	s.prompt(0, "go")
	s.call(5, "b", "Bash")
	s.input(6, "b", obj{"command": "go test ./..."})
	s.line(6, "session/request_permission", obj{"id": "p1", "params": obj{"toolCall": obj{"toolCallId": "b"}}})
	s.line(16, "permission", obj{"request": "p1"})
	s.wait(21, "b", "slot", 16, 21)
	s.ran(41, "b", 20_000)
	s.result(41, "b", "completed")
	s.tool(50, 80, "w", "mcp__clubmate__agents_wait")
	s.end(100)

	require.Len(t, s.rows, 1)
	assert.Equal(t, turntimes.Parts{Tools: 20_000, User: 10_000, Slot: 5_000, Child: 30_000, Model: 35_000}, s.rows[0].Parts)
	bash := toolOf(t, s.rows[0].Tools, "go test")
	assert.Equal(t, []int64{20_000}, bash.Exact)
	assert.Equal(t, int64(15_000), bash.Wait)
	assert.Equal(t, s.off, s.rows[0].Off)
}

func TestTurnThatAnotherAgentStartedCounts(t *testing.T) {
	s := newScript(t, "claude")
	s.turn++
	s.line(0, "session/prompt", obj{"sessionId": "claude-1", "prompt": []obj{{"type": "text", "text": "Go"}}, "from": "agt_parent", "relayed": true})
	s.end(4)
	require.Len(t, s.rows, 1)
	assert.Equal(t, 4*time.Second, s.rows[0].To.Sub(s.rows[0].From))
}

func TestArgumentsAreModelTime(t *testing.T) {
	t.Parallel()
	s := newScript(t, "claude")
	s.prompt(0, "go")
	s.call(0, "w", "Write")
	for i := range 3 {
		s.input(float64(i*10), "w", obj{"content": strings.Repeat("x", i+1)})
	}
	s.result(21, "w", "completed")
	s.end(21)

	assert.Equal(t, []int64{1_000}, toolOf(t, s.rows[0].Tools, "Write").Estimated)
	assert.Equal(t, int64(20_000), s.rows[0].Parts.Model)
}

func TestParallelCallsKeepTheirFullTime(t *testing.T) {
	t.Parallel()
	for name, exact := range map[string]bool{"exact": true, "estimated": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newScript(t, "claude")
			s.prompt(0, "go")
			s.call(0, "a", "Read")
			s.call(0, "b", "Grep")
			if exact {
				s.ran(10, "a", 10_000)
				s.ran(10, "b", 10_000)
			}
			s.result(10, "a", "completed")
			s.result(10, "b", "completed")
			s.end(10)

			read, grep := toolOf(t, s.rows[0].Tools, "Read"), toolOf(t, s.rows[0].Tools, "Grep")
			assert.Equal(t, int64(10_000), s.rows[0].Parts.Tools)
			if exact {
				assert.Equal(t, []int64{10_000}, read.Exact)
				assert.Equal(t, []int64{10_000}, grep.Exact)
				return
			}
			assert.Equal(t, []int64{10_000}, read.Estimated)
			assert.Equal(t, []int64{0}, grep.Estimated)
			assert.Empty(t, read.Exact)
			assert.Equal(t, int64(10_000), grep.Wait)
		})
	}
}

func TestInnerCallsStandApart(t *testing.T) {
	t.Parallel()
	s := newScript(t, "claude")
	s.prompt(0, "go")
	s.call(0, "agent", "Agent")
	sub := obj{"agentSession": "sub-1"}
	s.call(1, "i1", "Bash", sub)
	s.input(1, "i1", obj{"command": "ls"}, sub)
	s.result(3, "i1", "completed", sub)
	s.call(4, "i2", "Read", sub)
	s.result(5, "i2", "completed", sub)
	s.result(10, "agent", "completed")
	s.end(12)

	row := s.rows[0]
	require.Len(t, row.Tools, 1)
	assert.Equal(t, []int64{10_000}, toolOf(t, row.Tools, "Agent").Estimated)
	assert.Equal(t, []int64{2_000}, toolOf(t, row.Inner, "ls").Estimated)
	assert.Equal(t, []int64{1_000}, toolOf(t, row.Inner, "Read").Estimated)
	assert.Equal(t, turntimes.Parts{Tools: 10_000, Model: 2_000}, row.Parts)
}

func TestCodexCallWithoutTimeIsNotMeasured(t *testing.T) {
	t.Parallel()
	for agent, measured := range map[string]bool{"claude": true, "codex": false} {
		t.Run(agent, func(t *testing.T) {
			t.Parallel()
			s := newScript(t, agent)
			s.prompt(0, "go")
			s.update(2, obj{"sessionUpdate": "agent_message_chunk", "content": obj{"type": "text", "text": "x"}})
			s.update(12, obj{"sessionUpdate": "tool_call", "toolCallId": "c", "name": "exec_command", "kind": "execute", "rawInput": obj{"command": "make app"}})
			s.result(12.005, "c", "completed")
			s.end(15)

			mk := toolOf(t, s.rows[0].Tools, "make")
			if measured {
				assert.Equal(t, []int64{5}, mk.Estimated)
				assert.Zero(t, s.rows[0].Parts.Unknown)
				return
			}
			assert.Equal(t, 1, mk.NotMeasured)
			assert.Empty(t, mk.Estimated)
			assert.Nil(t, mk.Top)
			assert.Equal(t, int64(10_005), s.rows[0].Parts.Unknown)
			assert.Equal(t, int64(15_000), sum(s.rows[0].Parts))
		})
	}
}

func TestTurnWithNoEndClosesAtItsLastEvent(t *testing.T) {
	t.Parallel()
	s := newScript(t, "claude")
	s.prompt(0, "go")
	s.tool(1, 4, "a", "Read")
	before := s.off
	s.prompt(600, "again")
	s.end(610)
	s.update(620, obj{"sessionUpdate": "agent_message_chunk", "content": obj{"type": "text", "text": "x"}})
	s.tool(621, 625, "b", "Grep")
	s.update(630, obj{"sessionUpdate": "usage_update", "used": 1, "cost": obj{"amount": 1}})

	require.Len(t, s.rows, 3)
	assert.True(t, s.rows[0].Cut)
	assert.Equal(t, at(4), s.rows[0].To)
	assert.Equal(t, before, s.rows[0].Off)
	assert.False(t, s.rows[1].Cut)
	assert.True(t, s.rows[2].Own)
	assert.False(t, s.rows[2].Cut)
	assert.Equal(t, 2, s.rows[2].Turn)
	assert.Equal(t, int64(10_000), sum(s.rows[2].Parts))

	s.prompt(700, "third")
	s.tool(701, 703, "c", "Read")
	live, ok := s.meter.Open(at(710))
	require.True(t, ok)
	assert.Equal(t, at(710), live.To)
	closed, ok := s.meter.Close()
	require.True(t, ok)
	assert.True(t, closed.Cut)
	assert.Equal(t, at(703), closed.To)
}

func TestCallThatNeverRan(t *testing.T) {
	t.Parallel()
	s := newScript(t, "claude")
	s.prompt(0, "go")
	s.call(0, "a", "Read")
	s.ran(1, "a", 1_000)
	s.result(1, "a", "completed")
	s.tool(2, 2, "x", "Grep")
	s.call(3, "b", "Edit")
	s.result(5, "b", "failed")
	s.end(6)

	edit := toolOf(t, s.rows[0].Tools, "Edit")
	assert.Equal(t, 1, edit.Failed)
	assert.Empty(t, edit.Estimated)
	assert.Zero(t, edit.NotMeasured)
	assert.Equal(t, int64(2_000), s.rows[0].Parts.Checks)
}

func TestQuestionTimeIsNotToolTime(t *testing.T) {
	t.Parallel()
	s := newScript(t, "claude")
	s.prompt(0, "go")
	s.call(0, "q", "AskUserQuestion")
	s.line(3, "elicitation/create", obj{"id": "e1", "params": obj{"toolCallId": "q", "mode": "form"}})
	s.line(58, "elicitation", obj{"request": "e1"})
	s.ran(60, "q", 60_000)
	s.result(60, "q", "completed")
	s.end(60)

	assert.Equal(t, []int64{5_000}, toolOf(t, s.rows[0].Tools, "AskUserQuestion").Exact)
	assert.Equal(t, turntimes.Parts{Tools: 5_000, User: 55_000}, s.rows[0].Parts)
}

func TestLimitStandsBesideTheTurn(t *testing.T) {
	t.Parallel()
	s := newScript(t, "claude")
	s.prompt(0, "go")
	s.end(10)
	s.prompt(3_610, turntimes.LimitPrompt+". Continue.")
	s.end(3_620)
	s.update(3_621, obj{"sessionUpdate": "notice", "title": turntimes.LimitNotice + "; continuing at 5"})
	s.prompt(3_720, "continue please")
	s.end(3_730)
	s.prompt(9_000, "later")
	s.end(9_001)

	assert.Equal(t, []int64{3_600_000, 100_000, 0, 0}, []int64{s.rows[0].Limit, s.rows[1].Limit, s.rows[2].Limit, s.rows[3].Limit})
	assert.Equal(t, int64(10_000), sum(s.rows[0].Parts))
}

func options(current string) obj {
	return obj{"configOptions": []obj{{"id": "model", "category": "model", "currentValue": current, "options": []obj{
		{"value": "default", "name": "Default (recommended)"}, {"value": "opus", "name": "Opus 5.5"}, {"value": "sonnet", "name": "Sonnet 5.6"},
	}}}}
}

func TestEachTurnKeepsItsOwnModel(t *testing.T) {
	t.Parallel()
	s := newScript(t, "claude")
	s.line(0, "session/new", options("opus"))
	s.prompt(1, "a")
	s.end(2)
	s.line(3, "session/set_config_option", options("sonnet"))
	s.prompt(4, "b")
	s.end(5)
	s.line(6, "session/set_config_option", options("default"))
	s.prompt(7, "c")
	s.end(8)
	s.prompt(9, "d")
	s.end(12)
	s.keep(s.meter.AddRequests("claude-1", []claudectx.Request{
		{ID: "m1", At: at(10), Model: "claude-opus-5-6", Out: 50},
		{ID: "m2", At: at(10), Model: "claude-haiku-5-5", Out: 900, Sub: true},
	}))

	models := make([]string, 0, len(s.rows))
	for _, r := range s.rows {
		models = append(models, r.Model)
	}
	assert.Equal(t, []string{"Opus 5.5", "Sonnet 5.6", "Default (recommended)", "Opus 5.6"}, models)
}

func TestModelLabel(t *testing.T) {
	t.Parallel()
	for id, want := range map[string]string{
		"claude-opus-5-6": "Opus 5.6", "claude-haiku-5-5-20260901": "Haiku 5.5", "claude-opus-5-6[1m]": "Opus 5.6", "claude-fable-5": "Fable 5", "gpt-9": "gpt-9",
	} {
		assert.Equal(t, want, turntimes.ModelLabel(id), id)
	}
}

func TestRepeatedWaitCountsOnce(t *testing.T) {
	t.Parallel()
	s := newScript(t, "claude")
	s.prompt(0, "go")
	s.call(0, "a", "Read")
	s.ran(0, "a", 0)
	s.result(0, "a", "completed")
	s.call(0, "b", "Bash")
	s.input(0, "b", obj{"command": "make"})
	s.wait(900, "b", "slot", 0, 900)
	s.wait(900, "b", "slot", 0, 600)
	s.result(900, "b", "failed")
	s.end(900)

	assert.Equal(t, turntimes.Parts{Slot: 900_000}, s.rows[0].Parts)
	assert.Equal(t, int64(900_000), toolOf(t, s.rows[0].Tools, "make").Wait)
}

func TestRewoundTurnStaysInTheSums(t *testing.T) {
	t.Parallel()
	s := newScript(t, "claude")
	s.prompt(0, "a")
	s.end(1)
	s.prompt(2, "b")
	s.end(4)
	s.line(5, "rewind", obj{"turn": 2})
	s.prompt(6, "c")
	s.end(9)

	r := turntimes.Session(s.rows, 0, nil)
	assert.Equal(t, 3, r.Turns)
	assert.Equal(t, int64(6_000), r.Total)
}

func TestLateRecordRewritesTheRow(t *testing.T) {
	t.Parallel()
	s := newScript(t, "claude")
	s.prompt(0, "go")
	s.call(0, "a", "Read")
	s.result(10, "a", "completed")
	s.end(10)
	off := s.off
	require.Equal(t, []int64{10_000}, toolOf(t, s.rows[0].Tools, "Read").Estimated)

	s.ran(10.2, "a", 4_000)

	require.Len(t, s.rows, 1)
	assert.Equal(t, []int64{4_000}, toolOf(t, s.rows[0].Tools, "Read").Exact)
	assert.Equal(t, turntimes.Parts{Tools: 4_000, Checks: 6_000}, s.rows[0].Parts)
	assert.Equal(t, off, s.rows[0].Off)
}

func TestForkCountsOnlyItsOwnRequests(t *testing.T) {
	t.Parallel()
	s := newScript(t, "claude")
	s.prompt(100, "go")
	s.end(110)
	s.prompt(200, "again")
	s.end(210)
	s.keep(s.meter.AddRequests("claude-1", []claudectx.Request{
		{ID: "parent", At: at(50), Model: "claude-opus-5-6", Out: 1_000},
		{ID: "m1", At: at(105), Model: "claude-opus-5-6", Out: 10, Fresh: 20, Reread: 30, Advisor: 5},
		{ID: "m2", At: at(150), Model: "claude-haiku-5-5", Out: 1, Fresh: 2, Reread: 3, Sub: true},
		{ID: "m1", At: at(105), Model: "claude-opus-5-6", Out: 10},
	}))

	assert.Equal(t, &turntimes.Tokens{Requests: 1, Out: 10, Fresh: 20, Reread: 30, SubFresh: 3, SubReread: 3, Advisor: 5}, s.rows[0].Tokens)
	assert.Nil(t, s.rows[1].Tokens)

	again := turntimes.NewMeter("claude", &s.rows[1])
	rows := again.AddRequests("claude-1", []claudectx.Request{{ID: "m1", At: at(105), Out: 10}, {ID: "m3", At: at(205), Model: "claude-opus-5-6", Out: 7}})
	require.Len(t, rows, 1)
	assert.Equal(t, s.rows[1].ID, rows[0].ID)
	assert.Equal(t, int64(7), rows[0].Tokens.Out)
}

func TestTurnsOfTwoClaudeSessionsKeepTheirTokens(t *testing.T) {
	t.Parallel()
	s := newScript(t, "claude")
	asked := map[string][]claudectx.Request{}
	for i := range 8 {
		claude := "claude-1"
		if i > 2 {
			claude = "claude-2"
		}
		sec := float64(i * 10)
		s.turn++
		s.line(sec, "session/prompt", obj{"sessionId": claude, "prompt": []obj{{"type": "text", "text": "go"}}})
		s.end(sec + 9)
		asked[claude] = append(asked[claude], claudectx.Request{ID: strconv.Itoa(i), At: at(sec + 5), Model: "claude-opus-5-6", Out: int64(i + 1)})
	}
	for _, claude := range s.meter.ClaudeSessions() {
		s.keep(s.meter.AddRequests(claude, asked[claude]))
	}

	for i, r := range s.rows {
		require.NotNil(t, r.Tokens, i)
		assert.Equal(t, int64(i+1), r.Tokens.Out)
	}
}

func TestResultTokensCountTextAndPictures(t *testing.T) {
	t.Parallel()
	const pixel = "iVBORw0KGgoAAAANSUhEUgAAA+gAAAPoCAYAAABNo9TkAAAA"
	s := newScript(t, "claude")
	s.prompt(0, "go")
	s.call(0, "a", "Read")
	s.update(1, obj{"sessionUpdate": "tool_call_update", "toolCallId": "a", "status": "completed", "rawOutput": []obj{}, "content": []obj{
		{"type": "content", "content": obj{"type": "text", "text": strings.Repeat("я", 220)}},
		{"type": "content", "content": obj{"type": "image", "mimeType": "image/png", "data": pixel}},
	}})
	s.end(2)

	assert.Equal(t, int64(100+1000*1000/750), toolOf(t, s.rows[0].Tools, "Read").Tokens)
}

func (s *script) fails(sec float64, id, text string) {
	s.update(sec, obj{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "failed", "content": []obj{{"type": "content", "content": obj{"type": "text", "text": text}}}})
}

func TestRealCallsThatClaudeDroppedHaveNoTime(t *testing.T) {
	t.Parallel()
	t.Run("stopped before it ran", func(t *testing.T) {
		t.Parallel()
		row := replay(t, "call_stopped").rows[0]
		dropped := toolOf(t, row.Tools, "Bash")
		assert.Equal(t, turntimes.Tool{Name: "Bash", Failed: 1, NeverRan: 1, Tokens: dropped.Tokens}, dropped)
		assert.Equal(t, []int64{142, 700}, toolOf(t, row.Tools, "git").Estimated)
		assert.Equal(t, turntimes.Parts{Tools: 842, Model: 129_870}, row.Parts)
	})
	t.Run("its answer was lost", func(t *testing.T) {
		t.Parallel()
		row := replay(t, "advisor_lost").rows[0]
		advisor := toolOf(t, row.Tools, "advisor")
		assert.Equal(t, []int64{60_609}, advisor.Estimated)
		assert.Equal(t, 1, advisor.NotMeasured)
		assert.Equal(t, int64(60_609), advisor.Top.Run)
		assert.Zero(t, advisor.Wait+row.Parts.Checks+row.Parts.Unknown)
	})
}

func TestFailedCallKeepsOnlyTheTimeItWorked(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		tool, text string
		hooks      bool
		want       turntimes.Tool
		parts      turntimes.Parts
	}{
		"the advisor has no hook, its failure took time": {
			tool: "advisor", text: "Advisor error: execution_time_exceeded", hooks: true,
			want:  turntimes.Tool{Estimated: []int64{360_000}, Top: &turntimes.Top{Call: "c", Run: 360_000, Estimated: true}},
			parts: turntimes.Parts{Tools: 361_000, Model: 9_000},
		},
		"a replaced answer, with hooks": {
			tool: "advisor", text: "Claude Code replaced the response that made this tool call, and stopped the call. If it had started, some of its effects may have happened.", hooks: true,
			want:  turntimes.Tool{NotMeasured: 1},
			parts: turntimes.Parts{Tools: 1_000, Model: 369_000},
		},
		"a hook refused it": {
			tool: "Edit", text: "PreToolUse:Edit hook error: not in this folder",
			want:  turntimes.Tool{NeverRan: 1, Wait: 360_000},
			parts: turntimes.Parts{Tools: 1_000, Checks: 360_000, Model: 9_000},
		},
		"no slot came": {
			tool: "Edit", text: `PreToolUse:Edit hook error: [Clubmate slots] no test slot in 6m: 2 of 2 in use by "x"`,
			want:  turntimes.Tool{NeverRan: 1, Wait: 360_000},
			parts: turntimes.Parts{Tools: 1_000, Slot: 360_000, Model: 9_000},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newScript(t, "claude")
			s.prompt(0, "go")
			s.call(0, "r", "Read")
			if c.hooks {
				s.ran(1, "r", 1_000)
			}
			s.result(1, "r", "completed")
			s.call(5, "c", c.tool)
			s.fails(365, "c", c.text)
			s.end(370)

			got := toolOf(t, s.rows[0].Tools, c.tool)
			c.want.Name, c.want.Failed, c.want.Tokens = c.tool, 1, got.Tokens
			assert.Equal(t, c.want, got)
			assert.Equal(t, c.parts, s.rows[0].Parts)
		})
	}
}

func TestCallWhoseAnswerNeverCame(t *testing.T) {
	t.Parallel()
	s := newScript(t, "claude")
	s.prompt(0, "go")
	s.used(1)
	s.call(2, "lost", "Bash")
	s.used(3)
	s.tool(4, 5, "r", "Read")
	s.used(6)
	s.call(7, "cut", "Bash")
	s.input(8, "cut", obj{"command": "go test ./..."})
	s.end(20)

	row := s.rows[0]
	assert.Equal(t, 1, toolOf(t, row.Tools, "Bash").NotMeasured)
	assert.Equal(t, []int64{12_000}, toolOf(t, row.Tools, "go test").Estimated)
	assert.Equal(t, turntimes.Parts{Tools: 13_000, Model: 7_000}, row.Parts)

	s.fails(400, "cut", "Claude stopped this tool call before it ran.")
	require.Len(t, s.rows, 1)
	stopped := toolOf(t, s.rows[0].Tools, "go test")
	assert.Equal(t, 1, stopped.NeverRan)
	assert.Nil(t, stopped.Top)
	assert.Equal(t, turntimes.Parts{Tools: 1_000, Model: 19_000}, s.rows[0].Parts)
}

func TestCallBehindOneThatWaitsDoesNotTakeItsTime(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		read float64
		run  int64
	}{"it came after": {read: 481, run: 1_000}, "it ran beside": {read: 3, run: 3_000}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newScript(t, "claude")
			s.prompt(0, "go")
			s.call(0, "b", "Edit")
			s.call(0, "r", "Read")
			if c.read < 480 {
				s.result(c.read, "r", "completed")
			}
			s.fails(480, "b", "PreToolUse:Edit hook error: [Clubmate slots] no test slot in 8m: 2 of 2 in use")
			if c.read > 480 {
				s.result(c.read, "r", "completed")
			}
			s.end(481)
			assert.Equal(t, []int64{c.run}, toolOf(t, s.rows[0].Tools, "Read").Estimated)
			assert.Equal(t, c.run, s.rows[0].Parts.Tools)
			assert.Equal(t, 481_000-c.run-s.rows[0].Parts.Model, s.rows[0].Parts.Slot)
		})
	}
}
