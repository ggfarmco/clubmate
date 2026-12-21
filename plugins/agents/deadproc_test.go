package main_test

import (
	"errors"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/plugins/internal/agentsapi"
)

func killAgent(t *testing.T, pid int) {
	t.Helper()
	require.NoError(t, syscall.Kill(pid, syscall.SIGKILL))
	testutil.Eventually(t, func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }, wait)
}

func (f *fixture) sentTo(t *testing.T, text string) int {
	t.Helper()
	return f.waitCall(t, "session/prompt", func(c fakeCall) bool { return promptText(t, c) == text }).PID
}

func TestPromptWhileTheDeadAgentDrainsRunsOnANewAgent(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true, "holdStderr": 4})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitStatus(t, workspace, session, "done")
	old := f.sentTo(t, "one")
	killAgent(t, old)

	f.prompt(t, workspace, session, "two")

	assert.NotEqual(t, old, f.sentTo(t, "two"))
	f.waitStatus(t, workspace, session, "done")
	assert.Equal(t, []string{"done", "done"}, turnStatuses(f.waitTurns(t, session, func(turns []agentsapi.Turn) bool { return len(turns) == 2 })))
	assert.Len(t, f.calls(t, "start"), 2)
	assert.Len(t, f.calls(t, "session/resume"), 1)
}

func TestResumeWhileTheAgentDrainsEndsTheCutTurnOnce(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true, "holdStderr": 4, "prompt": []map[string]any{{"match": "slow", "sleep": 120000}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "slow")
	killAgent(t, f.sentTo(t, "slow"))

	require.NoError(t, f.run(t, workspace, "agents.resume", map[string]any{"session": session}, nil))

	f.waitStatus(t, workspace, session, "idle")
	turns := f.waitTurns(t, session, func(turns []agentsapi.Turn) bool { return len(turns) > 0 })
	assert.Equal(t, []string{"error"}, turnStatuses(turns))
	assert.Len(t, f.calls(t, "session/resume"), 1)
}

func TestFailedReattachAfterACrashEndsTheTurnOnce(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"holdStderr": 4, "prompt": []map[string]any{{"match": "slow", "sleep": 120000}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "slow")
	killAgent(t, f.sentTo(t, "slow"))

	require.NoError(t, f.run(t, workspace, "agents.resume", map[string]any{"session": session}, nil))

	f.waitRecord(t, workspace, session, "the resume error", func(r record) bool {
		return r.Status == "error" && r.Error == "the agent cannot resume this session"
	})
	turns := f.waitTurns(t, session, func(turns []agentsapi.Turn) bool { return len(turns) >= 1 })
	assert.Equal(t, []string{"error"}, turnStatuses(turns))
}

func TestQueuedTurnAfterTheAgentExitsRunsOnANewAgent(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{"CLUBMATE_AGENTS_ATTACH_HOLD=1500ms"}, map[string]any{
		"resume":     true,
		"holdStderr": 4,
		"prompt":     []map[string]any{{"match": "slow", "sleep": 1000}},
		"after":      []map[string]any{{"match": "slow", "sleep": 400}, {"match": "slow", "exit": 3}},
	})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "slow")
	old := f.sentTo(t, "slow")
	f.prompt(t, workspace, session, "two")

	assert.NotEqual(t, old, f.sentTo(t, "two"))
	f.waitStatus(t, workspace, session, "done")
	turns := f.waitTurns(t, session, func(turns []agentsapi.Turn) bool { return len(turns) >= 2 })
	assert.Equal(t, "done", turns[len(turns)-1].Status)
	assert.NotContains(t, turnStatuses(turns), "error")
}

func TestAgentDyingBetweenTurnStartAndAttachRunsOnANewAgent(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{"CLUBMATE_AGENTS_ATTACH_HOLD=1500ms"}, map[string]any{"resume": true, "holdStderr": 6})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitStatus(t, workspace, session, "done")
	old := f.sentTo(t, "one")
	f.prompt(t, workspace, session, "two")
	f.waitStatus(t, workspace, session, "running")
	killAgent(t, old)

	assert.NotEqual(t, old, f.sentTo(t, "two"))
	f.waitStatus(t, workspace, session, "done")
	assert.Equal(t, []string{"done", "done"}, turnStatuses(f.waitTurns(t, session, func(turns []agentsapi.Turn) bool { return len(turns) == 2 })))
}

func TestPromptAfterTheIdleAgentExitWasProcessedRunsOnANewAgent(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitStatus(t, workspace, session, "done")
	old := f.sentTo(t, "one")
	killAgent(t, old)
	testutil.WaitEvents(t, f.h.Bus, "agents.proc.exited", func(events []bus.Event) bool { return len(events) == 1 })

	f.prompt(t, workspace, session, "two")

	assert.NotEqual(t, old, f.sentTo(t, "two"))
	f.waitStatus(t, workspace, session, "done")
	assert.Equal(t, []string{"done", "done"}, turnStatuses(f.waitTurns(t, session, func(turns []agentsapi.Turn) bool { return len(turns) == 2 })))
	assert.Len(t, f.calls(t, "start"), 2)
	assert.Len(t, f.calls(t, "session/resume"), 1)
}
