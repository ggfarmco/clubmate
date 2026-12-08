package main_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestQwenStartsOnlyAsAnAgentsChildWithItsModelAtLaunch(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{
		"CLUBMATE_AGENTS_COMMAND_QWEN=" + testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakeagent"),
		"CLUBMATE_QWEN_BASE_URL=http://127.0.0.1:9/v1",
	}, map[string]any{})
	workspace := f.workspace(t, newRepo(t))

	require.ErrorContains(t, f.run(t, workspace, "agents.new", map[string]any{"agent": "qwen"}, nil), "only an agent session may start this agent, as its child: Qwen (local)")

	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{"agent": "qwen", "model": "trymirai/Qwen4-35B-A3B-M"}).Session

	rec := f.waitStatus(t, workspace, kid, "idle")
	assert.Equal(t, "qwen", rec.Agent)
	assert.Equal(t, "trymirai/Qwen4-35B-A3B-M", rec.StartModel)
	assert.Empty(t, rec.StartNotice)
	for _, c := range f.calls(t, "session/set_config_option") {
		assert.NotContains(t, string(c.Params), "Qwen4")
	}
}

func TestOnlyDeletingAQwenSessionRemovesItsHome(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{
		"CLUBMATE_AGENTS_COMMAND_QWEN=" + testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakeagent"),
		"CLUBMATE_QWEN_BASE_URL=http://127.0.0.1:9/v1",
	}, map[string]any{})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{"agent": "qwen"}).Session
	f.waitStatus(t, workspace, kid, "idle")
	homes := filepath.Join(f.h.Dirs.PluginState("agents"), "qwen-code", "homes")

	f.close(t, workspace, kid)
	require.DirExists(t, filepath.Join(homes, kid))
	require.NoError(t, f.run(t, workspace, "agents.delete", map[string]any{"session": kid}, nil))
	assert.NoDirExists(t, filepath.Join(homes, kid))

	require.NoError(t, os.MkdirAll(filepath.Join(homes, parent), 0o755))
	require.NoError(t, f.run(t, workspace, "agents.delete", map[string]any{"session": parent}, nil))
	assert.DirExists(t, filepath.Join(homes, parent))
}

func TestQwenUsageChunkAfterATurnStartsNoTurn(t *testing.T) {
	t.Parallel()
	gate := filepath.Join(t.TempDir(), "usage")
	f, workspace, parent, kid := startQwenDone(t, qwenUsage(gate, "memory"))

	write(t, gate, "")
	testutil.Eventually(t, func() bool { return f.transcriptHas(t, workspace, kid, "memory") }, wait)

	assert.Equal(t, "done", f.session(t, workspace, kid).Status)
	assert.Equal(t, "done", f.wait(t, workspace, parent, kid)[0].Status)
}

func TestQwenUsageChunkAfterACancelStartsNoTurn(t *testing.T) {
	t.Parallel()
	gate := filepath.Join(t.TempDir(), "usage")
	f, workspace, _, kid := startQwenDone(t, qwenUsage(gate, "memory"))
	require.NoError(t, f.run(t, workspace, "agents.cancel", map[string]any{"session": kid}, nil))

	write(t, gate, "")
	testutil.Eventually(t, func() bool { return f.transcriptHas(t, workspace, kid, "memory") }, wait)

	assert.Equal(t, "done", f.session(t, workspace, kid).Status)
}

func TestQwensOwnTurnRunsFromItsStartToItsEndOrACancel(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	first, end, second, usage := filepath.Join(dir, "first"), filepath.Join(dir, "end"), filepath.Join(dir, "second"), filepath.Join(dir, "usage")
	after := []map[string]any{
		{"await": first}, {"request": "_qwencode/start_turn"},
		{"await": end}, {"notify": "_qwencode/end_turn"},
		{"await": second}, {"request": "_qwencode/start_turn"},
	}
	f, workspace, _, kid := startQwenDone(t, append(after, qwenUsage(usage, "memory")...))

	write(t, first, "")
	f.waitStatus(t, workspace, kid, "running")
	assert.JSONEq(t, `{"accepted":true}`, string(f.waitCall(t, "request_response", func(fakeCall) bool { return true }).Params))
	write(t, end, "")
	f.waitStatus(t, workspace, kid, "done")

	write(t, second, "")
	f.waitStatus(t, workspace, kid, "running")
	require.NoError(t, f.run(t, workspace, "agents.cancel", map[string]any{"session": kid}, nil))
	f.waitStatus(t, workspace, kid, "done")
	write(t, usage, "")
	testutil.Eventually(t, func() bool { return f.transcriptHas(t, workspace, kid, "memory") }, wait)

	assert.Equal(t, "done", f.session(t, workspace, kid).Status)
}

func TestAParentsRefusalThatEndsAQwenTurnGetsOneFollowUp(t *testing.T) {
	t.Parallel()
	f, workspace, parent, kid := startQwenAsking(t)

	require.NoError(t, f.runAs(t, workspace, parent, "agents.permission", map[string]any{"session": kid, "request": "permission-1", "option": "no"}, nil))

	f.waitStatus(t, workspace, kid, "done")
	sent := f.promptsTo(t, f.agentID(t, workspace, kid), "The parent refused this call")
	require.Len(t, sent, 1)
	assert.Contains(t, sent[0], "Refused call: make deploy")
}

func TestNoFollowUpAfterAUsersRefusalOrWhenTheQwenTurnGoesOn(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		after    []map[string]any
		byParent bool
	}{
		"the user refuses": {},
		"the turn goes on": {byParent: true, after: []map[string]any{{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "done another way"}}}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, workspace, parent, kid := startQwenAsking(t, tc.after...)

			if tc.byParent {
				require.NoError(t, f.runAs(t, workspace, parent, "agents.permission", map[string]any{"session": kid, "request": "permission-1", "option": "no"}, nil))
			} else {
				f.h.Event(t, workspace, "agents.main", kid+"/permission/permission-1", "permission", map[string]any{"request": "permission-1", "option": "no"})
			}

			f.waitStatus(t, workspace, kid, "done")
			assert.Empty(t, f.promptsTo(t, f.agentID(t, workspace, kid), "The parent refused this call"))
		})
	}
}

func startQwenAsking(t *testing.T, after ...map[string]any) (*fixture, string, string, string) {
	t.Helper()
	ask := map[string]any{"match": "deploy it", "permission": map[string]any{
		"toolCall": map[string]any{"toolCallId": "t1", "title": "Deploy", "kind": "execute", "rawInput": map[string]any{"command": "make deploy"}},
		"options":  []map[string]any{{"optionId": "no", "name": "Reject", "kind": "reject_once"}},
	}}
	for _, step := range after {
		step["match"] = "deploy it"
	}
	f := startEnv(t, []string{
		"CLUBMATE_AGENTS_COMMAND_QWEN=" + testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakeagent"),
		"CLUBMATE_QWEN_BASE_URL=http://127.0.0.1:9/v1",
	}, map[string]any{"prompt": append([]map[string]any{ask}, after...)})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{"agent": "qwen", "prompt": "deploy it"}).Session
	f.waitStatus(t, workspace, kid, "waiting")
	return f, workspace, parent, kid
}

func qwenUsage(gate, marker string) []map[string]any {
	return []map[string]any{
		{"await": gate},
		{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": ""}}},
		{"update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": marker, "title": marker, "kind": "other", "status": "completed"}},
	}
}

func startQwenDone(t *testing.T, after []map[string]any) (*fixture, string, string, string) {
	t.Helper()
	f := startEnv(t, []string{
		"CLUBMATE_AGENTS_COMMAND_QWEN=" + testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakeagent"),
		"CLUBMATE_QWEN_BASE_URL=http://127.0.0.1:9/v1",
	}, map[string]any{"after": after})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{"agent": "qwen", "prompt": "go"}).Session
	f.waitStatus(t, workspace, kid, "done")
	return f, workspace, parent, kid
}

func TestQwensOwnTurnIsRefusedWhileATurnRuns(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{
		"CLUBMATE_AGENTS_COMMAND_QWEN=" + testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakeagent"),
		"CLUBMATE_QWEN_BASE_URL=http://127.0.0.1:9/v1",
	}, map[string]any{"prompt": []map[string]any{{"request": "_qwencode/start_turn"}}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{"agent": "qwen", "prompt": "go"}).Session

	assert.JSONEq(t, `{"accepted":false}`, string(f.waitCall(t, "request_response", func(fakeCall) bool { return true }).Params))
	f.waitStatus(t, workspace, kid, "done")
}
