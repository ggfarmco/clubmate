package main_test

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestStopEndsATurnThatWaitsForItsAgent(t *testing.T) {
	t.Parallel()
	network := holdFile(t)
	f := start(t, map[string]any{"resume": true, "resumeWait": network, "prompt": []map[string]any{{"match": "work", "fail": "Overloaded", "code": -32000}}})
	ws := f.workspace(t, newRepo(t))
	session := f.newSession(t, ws)
	f.waitStarted(t, ws, session)
	f.prompt(t, ws, session, "work")
	f.waitStatus(t, ws, session, "error")
	f.restartPlugin(t, ws)

	require.NoError(t, f.run(t, ws, "agents.resume", map[string]any{"session": session}, nil))
	f.waitCall(t, "session/resume", func(fakeCall) bool { return true })
	f.prompt(t, ws, session, "a person wrote this")
	stopped := time.Now()
	require.NoError(t, f.run(t, ws, "agents.cancel", map[string]any{"session": session}, nil))
	f.waitStatus(t, ws, session, "done")
	assert.Less(t, time.Since(stopped), testutil.Timeout(5*time.Second))

	require.NoError(t, os.WriteFile(network, nil, 0o600))
	f.prompt(t, ws, session, "next")
	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return promptText(t, c) == "a person wrote this\n\nnext" })
	continued, _ := f.sentTimes(t, "Continue the task")
	assert.Zero(t, continued)
}
