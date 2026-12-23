package main_test

import (
	"encoding/json"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func callOptions(always bool) []map[string]string {
	out := []map[string]string{{"optionId": "allow", "name": "Allow", "kind": "allow_once"}}
	if always {
		out = append(out, map[string]string{"optionId": "always", "name": "Always", "kind": "allow_always"})
	}
	return append(out, map[string]string{"optionId": "deny", "name": "Deny", "kind": "reject_once"})
}

func callSteps(match, session, id, tool string, input map[string]any, async bool) []map[string]any {
	call := map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": id, "kind": "execute", "status": "pending", "rawInput": map[string]any{}}
	perm := map[string]any{"match": match, "async": async, "permission": map[string]any{
		"toolCall": map[string]any{"toolCallId": id, "name": tool, "rawInput": input},
		"options":  callOptions(tool == "Agent"),
	}}
	update := map[string]any{"match": match, "update": call}
	if session != "" {
		update["session"], perm["session"] = session, session
	}
	return []map[string]any{update, perm}
}

func bashSteps(match, id, command string, async bool) []map[string]any {
	return callSteps(match, "", id, "Bash", map[string]any{"command": command, "description": id}, async)
}

const callReview = "[Clubmate Tool call review]"

func reviewSteps() []map[string]any {
	return []map[string]any{{"match": callReview, "wait": "/dev/null/never"}, {"match": callReview, "fail": "reviewed"}}
}

func callScript(steps ...[]map[string]any) map[string]any {
	all := reviewSteps()
	for _, s := range steps {
		all = append(all, s...)
	}
	return map[string]any{"prompt": all, "modes": map[string]any{"currentModeId": "auto", "availableModes": []map[string]any{{"id": "auto", "name": "Auto"}}}}
}

func (f *fixture) addContainsGate(t *testing.T, workspace, repo, tool, text string) gateListed {
	t.Helper()
	var g gateListed
	require.NoError(t, f.run(t, workspace, "agents.gate-add", map[string]any{"repo": repo, "point": "tool", "tool": tool, "how": "contains", "text": text}, &g))
	return g
}

func (f *fixture) waitHeldCall(t *testing.T, workspace, session string, holds int) record {
	t.Helper()
	return f.waitRecord(t, workspace, session, "a held call", func(r record) bool {
		return len(r.Calls) == holds && !slices.ContainsFunc(r.Calls, func(c callRow) bool { return !c.Held })
	})
}

func gateMarkOf(t *testing.T, tr transcript, call string) map[string]json.RawMessage {
	t.Helper()
	i := slices.IndexFunc(tr.Entries, func(e entry) bool { return e.Kind == "tool" && e.ID == call })
	require.GreaterOrEqual(t, i, 0, "no tool entry %s", call)
	var mark map[string]json.RawMessage
	if raw := tr.Entries[i].Tool["gate"]; raw != nil {
		require.NoError(t, json.Unmarshal(raw, &mark))
	}
	return mark
}

func (f *fixture) heldSession(t *testing.T) (string, string) {
	t.Helper()
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	f.addPushGate(t, workspace, repo)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "push")
	f.waitHeldCall(t, workspace, session, 1)
	return workspace, session
}

const never = "/nonexistent/never"

func openTurn(match string) []map[string]any {
	return []map[string]any{{"match": match, "wait": never}}
}

func pairScript() map[string]any {
	return callScript(bashSteps("push", "a", "git push", true), bashSteps("push", "b", "git fetch origin", true), openTurn("push"))
}

func (f *fixture) heldPair(t *testing.T, workspace, repo string) []string {
	t.Helper()
	return []string{f.addPushGate(t, workspace, repo).ID, f.addContainsGate(t, workspace, repo, "Bash", "origin").ID}
}

func TestCloseEndsTheHeldRequest(t *testing.T) {
	t.Parallel()
	f := start(t, callScript(bashSteps("push", "push1", "git push", false)))
	workspace, session := f.heldSession(t)

	require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": session}, nil))

	got := f.waitStatus(t, workspace, session, "closed")
	assert.Empty(t, got.Calls)
	assert.Nil(t, gateMarkOf(t, f.transcript(t, workspace, session), "push1"))
}

func TestDeadAgentProcessKeepsTheHold(t *testing.T) {
	t.Parallel()
	f := start(t, pairScript())
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	f.heldPair(t, workspace, repo)
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "push")
	f.waitHeldCall(t, workspace, session, 2)

	require.NoError(t, syscall.Kill(f.calls(t, "start")[0].PID, syscall.SIGKILL))

	f.waitRecord(t, workspace, session, "the holds kept", func(r record) bool {
		return len(r.Calls) == 2 && !slices.ContainsFunc(r.Calls, func(c callRow) bool { return c.Held }) && r.Status == "error"
	})
	testutil.Never(t, func() bool { return f.session(t, workspace, session).Status != "error" }, time.Second)
}
