package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
)

func (r *timesRig) serve(t *testing.T) {
	t.Helper()
	r.k = r.open(t)
	r.drain()
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.k.run()
	}()
	t.Cleanup(func() {
		close(r.a.quit)
		<-done
	})
}

func (r *timesRig) times(t *testing.T, cmd pluginsdk.CommandRun, args timesArgs) (map[string]any, error) {
	t.Helper()
	cmd.WorkspaceID = "w"
	out, err := r.a.timesCommand(t.Context(), cmd, args)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	var m map[string]any
	require.NoError(t, json.Unmarshal(raw, &m))
	return m, nil
}

func TestTimesCommandRefusesWrongArguments(t *testing.T) {
	t.Parallel()
	r := newTimesRig(t)
	r.session("agt_1", "")
	r.writeLog(t, "agt_1", timesLines(t, "agt_1", 0, time.Now().Add(-time.Hour), 1))
	r.serve(t)

	for want, args := range map[string]timesArgs{
		"days is 7 or 30":                    {Days: new(8)},
		"turn needs a session":               {Turn: new(1)},
		"turn is 1 or more":                  {Session: "agt_1", Turn: new(0)},
		"are for the whole workspace":        {Session: "agt_1", Agent: agentClaude},
		"unknown agent session: agt_missing": {Session: "agt_missing"},
		"no turn 9":                          {Session: "agt_1", Turn: new(9)},
	} {
		_, err := r.times(t, pluginsdk.CommandRun{}, args)
		assert.ErrorContains(t, err, want)
	}
	got, err := r.times(t, pluginsdk.CommandRun{}, timesArgs{Session: "agt_1", Turn: new(1)})
	require.NoError(t, err)
	assert.EqualValues(t, 10_000, got["total"])
	assert.NotContains(t, got, "pending")
}

func TestTimesHidesAHiddenSessionFromAgents(t *testing.T) {
	t.Parallel()
	r := newTimesRig(t)
	r.session("agt_1", "")
	now := time.Now().UTC()
	r.a.addSession(record{ID: "agt_night", Workspace: "w", Worktree: r.repo, Agent: agentClaude, Status: statusIdle, Night: "tidy", CreatedAt: now, UpdatedAt: now}, true, nil)
	from := time.Now().Add(-time.Hour)
	r.writeLog(t, "agt_1", timesLines(t, "agt_1", 0, from, 1))
	r.writeLog(t, "agt_night", strings.ReplaceAll(timesLines(t, "agt_night", 0, from, 1), `"toolName":"Read"`, `"toolName":"Edit"`))
	r.serve(t)
	agent := pluginsdk.CommandRun{Agent: true, Caller: "agt_1"}

	_, err := r.times(t, agent, timesArgs{Session: "agt_night"})
	require.ErrorIs(t, err, errNoSession)
	longest := func(cmd pluginsdk.CommandRun) map[string]any {
		got, err := r.times(t, cmd, timesArgs{})
		require.NoError(t, err)
		assert.EqualValues(t, 2, got["turns"])
		out := map[string]any{}
		for _, x := range got["tools"].([]any) {
			tool := x.(map[string]any)
			out[tool["name"].(string)] = tool["longest"].(map[string]any)["session"]
		}
		return out
	}
	assert.Equal(t, map[string]any{"Read": "agt_1", "Edit": nil}, longest(agent))
	assert.Equal(t, map[string]any{"Read": "agt_1", "Edit": "agt_night"}, longest(pluginsdk.CommandRun{}))
}

func TestTimesSaysNotMeasured(t *testing.T) {
	t.Parallel()
	r := newTimesRig(t)
	now := time.Now().UTC()
	r.a.addSession(record{ID: "agt_codex", Workspace: "w", Worktree: r.repo, Agent: "codex", Status: statusIdle, CreatedAt: now, UpdatedAt: now}, true, nil)
	from := now.Add(-time.Hour)
	line := func(seq, ms int, kind, payload string) string {
		at, err := from.Add(time.Duration(ms) * time.Millisecond).MarshalText()
		require.NoError(t, err)
		return `{"workspace":"w","session":"agt_codex","turn":1,"seq":` + string(rune('0'+seq)) + `,"actor":"agent:codex","ts":"` + string(at) + `","kind":"` + kind + `","payload":` + payload + "}\n"
	}
	r.writeLog(t, "agt_codex", line(1, 0, kindPrompt, `{"prompt":[{"type":"text","text":"go"}]}`)+
		line(2, 5_000, kindUpdate, `{"sessionUpdate":"tool_call","toolCallId":"c1","kind":"edit","title":"Edit","status":"pending"}`)+
		line(3, 5_005, kindUpdate, `{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"completed"}`)+
		line(4, 9_000, kindTurnEnd, `{"stopReason":"end_turn"}`))
	r.serve(t)

	got, err := r.times(t, pluginsdk.CommandRun{}, timesArgs{Session: "agt_codex"})
	require.NoError(t, err)
	tool := got["tools"].([]any)[0].(map[string]any)
	assert.EqualValues(t, 1, tool["notMeasured"])
	assert.NotContains(t, tool, "total")
	assert.NotContains(t, tool, "median")
	assert.NotContains(t, got, "tokens")
}
