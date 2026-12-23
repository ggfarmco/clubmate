package main_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func (f *fixture) addPushGate(t *testing.T, workspace, repo string) gateListed {
	t.Helper()
	return f.addCommandGate(t, workspace, repo, "git push")
}

func (f *fixture) addCommandGate(t *testing.T, workspace, repo, text string) gateListed {
	t.Helper()
	var g gateListed
	require.NoError(t, f.run(t, workspace, "agents.gate-add", map[string]any{"repo": repo, "point": "tool", "how": "command", "text": text}, &g))
	return g
}

const finishedLead = "[Clubmate] Your background command finished"

func bgSteps(match, id, command, task, output string) []map[string]any {
	update := func(u map[string]any) map[string]any { return map[string]any{"match": match, "update": u} }
	return []map[string]any{
		update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "rawInput": map[string]any{"command": command, "run_in_background": true}}),
		update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "_meta": map[string]any{"claudeCode": map[string]any{"toolResponse": map[string]any{"backgroundTaskId": task}}}}),
		update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed", "rawOutput": "Command running in background with ID: " + task + ". Output is being written to: " + output + ". You will be notified when it completes."}),
	}
}

func followSteps(match, release, text, hold string) []map[string]any {
	steps := []map[string]any{
		{"match": match, "run": "while [ ! -e " + release + " ]; do sleep 0.05; done"},
		{"match": match, "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": text}}},
	}
	if hold != "" {
		steps = append(steps, map[string]any{"match": match, "wait": hold})
	}
	return append(steps, map[string]any{"match": match, "update": map[string]any{"sessionUpdate": "usage_update", "used": 1, "size": 10, "cost": map[string]any{"amount": 1, "currency": "USD"}}})
}

func (f *fixture) finishedPrompts(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, c := range f.calls(t, "session/prompt") {
		if strings.Contains(string(c.Params), finishedLead) {
			out = append(out, string(c.Params))
		}
	}
	return out
}

func (f *fixture) transcriptHas(t *testing.T, workspace, session, text string) bool {
	t.Helper()
	raw, err := json.Marshal(f.transcript(t, workspace, session))
	require.NoError(t, err)
	return strings.Contains(string(raw), text)
}

func busyWorktree(t *testing.T, stop bool) (*fixture, string, string, int) {
	t.Helper()
	dir := t.TempDir()
	release, output := filepath.Join(dir, "release"), filepath.Join(dir, "b1.output")
	write(t, output, "ok 1\ntests green\n")
	hold := ""
	if stop {
		hold = holdFile(t)
	}
	prompt := append(bgSteps("WATCH", "bg", "make test", "b1", output), map[string]any{"match": "SERVE", "shell": "while :; do sleep 0.1; done"})
	f := startEnv(t, []string{"CLUBMATE_AGENTS_HOOK_POLL=100ms"}, map[string]any{"resume": true, "prompt": prompt, "after": followSteps("WATCH", release, "tests green, pushing", hold)})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	server := f.newSession(t, workspace)
	f.prompt(t, workspace, server, "SERVE")
	f.waitCall(t, "shell", func(fakeCall) bool { return true })
	var shell int
	require.NoError(t, json.Unmarshal(f.calls(t, "shell")[0].Params, &shell))
	t.Cleanup(func() { _ = syscall.Kill(shell, syscall.SIGKILL) })
	f.waitStatus(t, workspace, server, "done")
	owner := f.newSession(t, workspace)
	f.prompt(t, workspace, owner, "WATCH")
	f.waitCall(t, "prompt_end", func(fakeCall) bool { return len(f.calls(t, "prompt_end")) >= 2 })
	f.addPushGate(t, workspace, repo)
	f.waitRecord(t, workspace, owner, "labelled", func(r record) bool { return r.Ungated != nil })
	write(t, release, "")
	testutil.Eventually(t, func() bool { return f.transcriptHas(t, workspace, owner, "tests green, pushing") }, wait)
	return f, workspace, owner, shell
}

func TestFollowUpThatRanToItsEndIsNotPromptedAgain(t *testing.T) {
	t.Parallel()
	f, workspace, owner, shell := busyWorktree(t, false)
	f.waitRecord(t, workspace, owner, "its own follow-up ended", func(r record) bool { return r.Status == "done" })

	require.NoError(t, syscall.Kill(shell, syscall.SIGKILL))

	f.waitRecord(t, workspace, owner, "re-attached", func(r record) bool { return r.Suspended && r.Ungated == nil })
	testutil.Never(t, func() bool { return len(f.finishedPrompts(t)) > 0 }, wait/10)
}
