package main_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const steerCutExplained = `[Clubmate] The tool call "swift test" (toolu_b) was stopped by the steering prompt from another agent session, not by the user. The user did not refuse it: ignore the "The user doesn't want to take this action" text and run the call again if you still need it.`

func toolStep(id, status string) map[string]any {
	kind := "tool_call_update"
	if status == "pending" {
		kind = "tool_call"
	}
	return map[string]any{"update": map[string]any{"sessionUpdate": kind, "toolCallId": id, "title": "swift test", "kind": "execute", "status": status}}
}

func cancelStep(id string) map[string]any {
	return map[string]any{"update": map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "failed", "rawOutput": "The user doesn't want to take this action right now. STOP what you are doing and wait for the user to tell you how to proceed.", "_meta": map[string]any{"claudeCode": map[string]any{"toolName": "Bash", "nonExecutionKind": "cancelled"}}}}
}

func matched(m map[string]any, match string) map[string]any {
	m["match"] = match
	return m
}

func (f *fixture) waitTool(t *testing.T, workspace, session string) {
	t.Helper()
	testutil.Eventually(t, func() bool { return len(ofKind(f.transcript(t, workspace, session).Entries, "tool")) == 1 }, wait)
}

func touch(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, nil, 0o600))
}

func TestAgentSteerWaitsForRunningToolCall(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	toolDone, turnDone := filepath.Join(dir, "tool"), filepath.Join(dir, "turn")
	f := start(t, map[string]any{"steering": true, "prompt": []map[string]any{toolStep("toolu_a", "pending"), {"await": toolDone}, toolStep("toolu_a", "completed"), {"await": turnDone}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitTool(t, workspace, session)

	f.agentPrompt(t, workspace, session, "two")
	f.prompt(t, workspace, session, "mine")

	testutil.Never(t, func() bool { return len(f.calls(t, "_session/steering")) != 0 }, time.Second)
	touch(t, toolDone)
	f.waitCall(t, "_session/steering", func(c fakeCall) bool { return strings.HasSuffix(promptText(t, c), "\n\ntwo") })
	f.waitCall(t, "_session/steering", func(c fakeCall) bool { return promptText(t, c) == "mine" })
	touch(t, turnDone)
	f.waitStatus(t, workspace, session, "done")
	testutil.Never(t, func() bool { return len(f.calls(t, "session/prompt")) != 1 }, time.Second)
}

func TestClubmateSteerTextWaitsForRunningToolCall(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	toolDone, turnDone := filepath.Join(dir, "tool"), filepath.Join(dir, "turn")
	f := start(t, map[string]any{"steering": true, "prompt": []map[string]any{toolStep("toolu_a", "pending"), {"await": toolDone}, toolStep("toolu_a", "completed"), {"await": turnDone}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitTool(t, workspace, session)

	for _, on := range []bool{true, false, true} {
		require.NoError(t, f.run(t, workspace, "agents.afk", map[string]any{"session": session, "on": on}, nil))
	}

	testutil.Never(t, func() bool { return len(f.calls(t, "_session/steering")) != 0 }, time.Second)
	touch(t, toolDone)
	f.waitCall(t, "_session/steering", func(c fakeCall) bool { return strings.HasPrefix(promptText(t, c), "[Clubmate AFK mode]") })
	touch(t, turnDone)
	f.waitStatus(t, workspace, session, "done")
	testutil.Never(t, func() bool { return len(f.calls(t, "_session/steering")) != 1 }, time.Second)
}

func TestHeldAFKTextIsDroppedWhenAFKEnds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	toolDone, turnDone := filepath.Join(dir, "tool"), filepath.Join(dir, "turn")
	f := start(t, map[string]any{"steering": true, "prompt": []map[string]any{toolStep("toolu_a", "pending"), {"await": toolDone}, toolStep("toolu_a", "completed"), {"await": turnDone}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitTool(t, workspace, session)
	for _, on := range []bool{true, false} {
		require.NoError(t, f.run(t, workspace, "agents.afk", map[string]any{"session": session, "on": on}, nil))
	}

	touch(t, toolDone)
	touch(t, turnDone)
	f.waitStatus(t, workspace, session, "done")
	testutil.Never(t, func() bool { return len(f.calls(t, "_session/steering")) != 0 }, time.Second)
}

func TestHeldSteerEndsTheCallersWaitOnce(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	toolDone, turnDone := filepath.Join(dir, "tool"), filepath.Join(dir, "turn")
	f := start(t, map[string]any{"steering": true, "prompt": []map[string]any{toolStep("toolu_a", "pending"), {"await": toolDone}, toolStep("toolu_a", "completed"), {"await": turnDone}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitTool(t, workspace, session)
	returned := make(chan error, 1)
	go func() {
		returned <- f.runAs(t, workspace, session, "agents.wait", map[string]any{"sessions": []string{session}, "timeout": 300}, nil)
	}()
	testutil.Never(t, func() bool { return len(returned) > 0 }, time.Second)

	f.agentPrompt(t, workspace, session, "two")

	testutil.Eventually(t, func() bool { return len(returned) > 0 }, wait)
	require.NoError(t, <-returned)
	go func() {
		returned <- f.runAs(t, workspace, session, "agents.wait", map[string]any{"sessions": []string{session}, "timeout": 300}, nil)
	}()
	testutil.Never(t, func() bool { return len(returned) > 0 }, time.Second)
	touch(t, toolDone)
	f.waitCall(t, "_session/steering", func(c fakeCall) bool { return strings.HasSuffix(promptText(t, c), "\n\ntwo") })
	touch(t, turnDone)
	testutil.Eventually(t, func() bool { return len(returned) > 0 }, wait)
	require.NoError(t, <-returned)
}

func TestParallelCallCancelledBySteerIsExplained(t *testing.T) {
	t.Parallel()
	turnDone := filepath.Join(t.TempDir(), "turn")
	f := start(t, map[string]any{"steering": true, "prompt": []map[string]any{{"await": turnDone}}, "steer": []map[string]any{
		matched(toolStep("toolu_a", "pending"), "two"),
		matched(toolStep("toolu_b", "pending"), "two"),
		matched(toolStep("toolu_a", "completed"), "two"),
		matched(cancelStep("toolu_b"), "two"),
	}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })

	f.agentPrompt(t, workspace, session, "two")

	told := f.waitCall(t, "_session/steering", func(c fakeCall) bool { return strings.HasPrefix(promptText(t, c), "[Clubmate]") })
	assert.Equal(t, steerCutExplained, promptText(t, told))
	testutil.Eventually(t, func() bool {
		return f.transcriptHas(t, workspace, session, "swift test was stopped by the prompt from another agent session, not by the user.")
	}, wait)
	touch(t, turnDone)
	f.waitStatus(t, workspace, session, "done")
}

func TestSendNowStopsTheTurnAndSendsTheWaitingMessage(t *testing.T) {
	t.Parallel()
	never := filepath.Join(t.TempDir(), "never")
	f := start(t, map[string]any{"steering": true, "prompt": []map[string]any{matched(toolStep("toolu_a", "pending"), "one"), matched(map[string]any{"await": never}, "one")}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitTool(t, workspace, session)
	f.prompt(t, workspace, session, "mine")
	main := f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(buttonsWith(n, "sendNow")) == 1 })

	f.h.Event(t, workspace, "agents.main", buttonsWith(main, "sendNow")[0].ID, "sendNow", nil)

	f.waitCall(t, "session/cancel", func(fakeCall) bool { return true })
	touch(t, never)
	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return promptText(t, c) == "mine" })
	f.waitStatus(t, workspace, session, "done")
	assert.Empty(t, f.calls(t, "_session/steering"))
}

func TestToolCallCutByUserSteerIsExplained(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cut, turnDone := filepath.Join(dir, "cut"), filepath.Join(dir, "turn")
	f := start(t, map[string]any{"steering": true, "prompt": []map[string]any{{"await": cut}, cancelStep("toolu_b"), {"await": turnDone}}, "steer": []map[string]any{
		matched(toolStep("toolu_b", "pending"), "mine"),
	}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })

	f.prompt(t, workspace, session, "mine")
	f.waitCall(t, "_session/steering", func(c fakeCall) bool { return promptText(t, c) == "mine" })
	f.waitTool(t, workspace, session)
	touch(t, cut)

	told := f.waitCall(t, "_session/steering", func(c fakeCall) bool { return strings.HasPrefix(promptText(t, c), "[Clubmate]") })
	assert.Equal(t, `[Clubmate] The tool call "swift test" (toolu_b) was stopped because the user sent a message while it ran. The user did not refuse the call: ignore the "The user doesn't want to take this action" text, read the user's message and run the call again if you still need it.`, promptText(t, told))
	testutil.Eventually(t, func() bool { return f.transcriptHas(t, workspace, session, "swift test was stopped by your message.") }, wait)
	touch(t, turnDone)
	f.waitStatus(t, workspace, session, "done")
}

func TestUserSteerKeepsTheAgentSteerExplained(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cut, turnDone := filepath.Join(dir, "cut"), filepath.Join(dir, "turn")
	f := start(t, map[string]any{"steering": true, "prompt": []map[string]any{{"await": cut}, cancelStep("toolu_b"), {"await": turnDone}}, "steer": []map[string]any{
		matched(toolStep("toolu_b", "pending"), "two"),
	}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })
	f.agentPrompt(t, workspace, session, "two")
	f.waitTool(t, workspace, session)

	f.prompt(t, workspace, session, "mine")
	touch(t, cut)

	told := f.waitCall(t, "_session/steering", func(c fakeCall) bool { return strings.HasPrefix(promptText(t, c), "[Clubmate]") })
	assert.Equal(t, steerCutExplained, promptText(t, told))
	touch(t, turnDone)
	f.waitStatus(t, workspace, session, "done")
}

func TestHeldSteerStaysQueuedWhileSentAndKeepsOrder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	toolDone, turnDone, steerGo := filepath.Join(dir, "tool"), filepath.Join(dir, "turn"), filepath.Join(dir, "steer")
	f := start(t, map[string]any{"steering": true,
		"prompt": []map[string]any{matched(toolStep("toolu_a", "pending"), "one"), matched(map[string]any{"await": toolDone}, "one"), matched(toolStep("toolu_a", "completed"), "one"), matched(map[string]any{"await": turnDone}, "one")},
		"steer":  []map[string]any{matched(map[string]any{"await": steerGo}, "two")},
	})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitTool(t, workspace, session)
	f.agentPrompt(t, workspace, session, "two")
	f.agentPrompt(t, workspace, session, "three")

	touch(t, toolDone)
	f.waitCall(t, "_session/steering", func(c fakeCall) bool { return strings.HasSuffix(promptText(t, c), "\n\ntwo") })
	testutil.Eventually(t, func() bool {
		raw, _, err := f.h.KV.Get(t.Context(), "agents", "session/"+workspace+"/"+session)
		require.NoError(t, err)
		return strings.Contains(string(raw), `"steering":true`) && strings.Contains(string(raw), "two")
	}, wait)
	touch(t, turnDone)
	f.waitCall(t, "prompt_end", func(fakeCall) bool { return true })
	testutil.Never(t, func() bool { return len(f.calls(t, "session/prompt")) != 1 || f.doneTurns(t, session) > 0 }, time.Second)

	touch(t, steerGo)
	sent := f.waitCall(t, "session/prompt", func(c fakeCall) bool { return strings.HasSuffix(promptText(t, c), "\n\nthree") })
	assert.NotContains(t, promptText(t, sent), "two")
	testutil.Eventually(t, func() bool { return f.doneTurns(t, session) == 1 }, wait)
	testutil.Never(t, func() bool { return f.doneTurns(t, session) != 1 }, time.Second)
}

func (f *fixture) doneTurns(t *testing.T, session string) int {
	t.Helper()
	return doneTurns(t, testutil.WaitEvents(t, f.h.Bus, "agents.turn", func([]bus.Event) bool { return true }), session)
}

func TestHeldSteerWaitsWhileAnotherCallRunsBesideTheWait(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	bashDone, waitDone, turnDone := filepath.Join(dir, "bash"), filepath.Join(dir, "wait"), filepath.Join(dir, "turn")
	f := start(t, map[string]any{"steering": true, "prompt": []map[string]any{
		toolStep("toolu_bash", "pending"), toolStep("toolu_wait", "pending"),
		{"await": bashDone}, toolStep("toolu_bash", "completed"),
		{"await": waitDone}, toolStep("toolu_wait", "completed"), {"await": turnDone},
	}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	testutil.Eventually(t, func() bool { return len(ofKind(f.transcript(t, workspace, session).Entries, "tool")) == 2 }, wait)
	returned := make(chan error, 1)
	go func() {
		returned <- f.runAs(t, workspace, session, "agents.wait", map[string]any{"sessions": []string{session}, "timeout": 300}, nil)
	}()
	f.agentPrompt(t, workspace, session, "two")

	testutil.Never(t, func() bool { return len(returned) > 0 }, time.Second)
	touch(t, bashDone)
	testutil.Eventually(t, func() bool { return len(returned) > 0 }, wait)
	require.NoError(t, <-returned)
	touch(t, waitDone)
	f.waitCall(t, "_session/steering", func(c fakeCall) bool { return strings.HasSuffix(promptText(t, c), "\n\ntwo") })
	touch(t, turnDone)
}

func TestHeldSteerSurvivesRestart(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true, "steering": true, "prompt": []map[string]any{matched(toolStep("toolu_a", "pending"), "long"), {"match": "long", "sleep": 5000}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "long")
	agentID := f.agentID(t, workspace, session)
	f.waitTool(t, workspace, session)
	f.agentPrompt(t, workspace, session, "two")
	testutil.Eventually(t, func() bool {
		raw, _, err := f.h.KV.Get(t.Context(), "agents", "session/"+workspace+"/"+session)
		require.NoError(t, err)
		return strings.Contains(string(raw), `"afterTool":true`)
	}, wait)

	f.restartPlugin(t, workspace)

	testutil.Eventually(t, func() bool {
		return len(f.promptsTo(t, agentID, cutOffText)) == 1 && len(f.promptsTo(t, agentID, "\n\ntwo")) == 1
	}, wait)
	f.waitStatus(t, workspace, session, "done")
}
