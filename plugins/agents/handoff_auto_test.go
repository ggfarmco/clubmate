package main_test

import (
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func say(match, text string) map[string]any {
	return map[string]any{"match": match, "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": text}}}
}

func autoHandedOff(t *testing.T, f *fixture, workspace, old string) (record, string) {
	t.Helper()
	closed := f.waitRecord(t, workspace, old, "a handoff", func(r record) bool { return r.HandoffTo != "" })
	next := f.waitStatus(t, workspace, closed.HandoffTo, "done")
	users := ofKind(f.transcript(t, workspace, next.ID).Entries, "user")
	require.NotEmpty(t, users)
	return next, users[0].Text
}

func TestAutoHandoffWaitsForAWaitingAskDoc(t *testing.T) {
	t.Parallel()
	notesHead := "[Clubmate handoff notes]"
	f := start(t, map[string]any{"prompt": []map[string]any{
		{"match": "report usage", "update": map[string]any{"sessionUpdate": "usage_update", "used": 412000, "size": 1000000}},
		say("report usage", "built it"),
		{"echo": true},
	}}, testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json"))
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	notesPrompts := func() bool {
		return slices.ContainsFunc(f.calls(t, "session/prompt"), func(c fakeCall) bool { return strings.Contains(string(c.Params), notesHead) })
	}
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)

	f.prompt(t, workspace, session, "report usage")
	f.waitPromptWith(t, "report usage")
	f.waitStatus(t, workspace, session, "done")

	testutil.Never(t, notesPrompts, 500*time.Millisecond)
	assert.Equal(t, []string{res.Request}, f.session(t, workspace, session).AskDocs)
	require.NoError(t, f.askEvent(t, workspace, session, res.Request, map[string]any{"op": "dismiss", "reason": "later"}))
	testutil.Eventually(t, notesPrompts, wait)
}

func TestHandoffLimitSettingSurvivesRestartAndMovesTheContextHandoff(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{
		{"match": "report usage", "update": map[string]any{"sessionUpdate": "usage_update", "used": 150000, "size": 1000000}},
		say("report usage", "built it"),
		say("[Clubmate handoff notes]", "nothing open"),
	}})
	workspace := f.workspace(t, newRepo(t))
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": "", "slot": "agents.settings", "nodeId": "handoff-limit", "action": "handoff-limit", "value": "100k"}, nil))
	testutil.Eventually(t, func() bool { return selectShown(t, f, "handoff-limit") == "100k" }, wait)

	f.restartPlugin(t, workspace)
	testutil.Eventually(t, func() bool { return selectShown(t, f, "handoff-limit") == "100k" }, wait)
	old := f.newSession(t, workspace)
	f.prompt(t, workspace, old, "report usage")
	next, brief := autoHandedOff(t, f, workspace, old)

	assert.Equal(t, "context", next.Handoff)
	assert.Contains(t, brief, "context 150k")
}

func TestACommandSentDuringAStartSeesTheStoredHandoffLimit(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	workspace := f.workspace(t, newRepo(t))
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": "", "slot": "agents.settings", "nodeId": "handoff-limit", "action": "handoff-limit", "value": "never"}, nil))
	testutil.Eventually(t, func() bool { return selectShown(t, f, "handoff-limit") == "never" }, wait)
	var reading atomic.Bool
	release := make(chan struct{})
	resume := sync.OnceFunc(func() { close(release) })
	t.Cleanup(resume)
	f.h.OnKVRead(t, "agents", "handoff.limit", func() error {
		reading.Store(true)
		<-release
		return nil
	})
	pid := f.agentsPID(t)
	require.NotZero(t, pid)
	require.NoError(t, syscall.Kill(pid, syscall.SIGKILL))
	testutil.Eventually(t, reading.Load, restartWait)

	var out struct {
		Session string `json:"session"`
	}
	client, done := f.h.Client(t), make(chan error, 1)
	go func() {
		done <- client.Call(t.Context(), "command.run", map[string]any{"id": "agents.new", "workspaceId": workspace, "args": map[string]any{}}, &out)
	}()
	testutil.Never(t, func() bool { return len(done) > 0 }, time.Second)
	resume()

	testutil.Eventually(t, func() bool { return len(done) > 0 }, restartWait)
	require.NoError(t, <-done)
	assert.Empty(t, f.session(t, workspace, out.Session).Handoff)
}
