package main_test

import (
	"crypto/sha256"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	decideText = "[Clubmate decide]"
	rcaText    = "[Clubmate root cause]"
)

func pickedArm(session, experiment string) bool {
	sum := sha256.Sum256([]byte(session + "\x00" + experiment))
	return binary.BigEndian.Uint64(sum[:8])%2 == 1
}

func (f *fixture) decideSession(t *testing.T, workspace string) string {
	t.Helper()
	for range 64 {
		if session := f.newSession(t, workspace); pickedArm(session, "decide") {
			return session
		}
	}
	require.FailNow(t, "no session got the decide arm")
	return ""
}

func (f *fixture) promptSent(t *testing.T, text string) string {
	t.Helper()
	return string(f.waitCall(t, "session/prompt", func(c fakeCall) bool { return strings.Contains(string(c.Params), text) }).Params)
}

func TestPromptArmSurvivesAPluginRestartAndAHandoff(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	workspace := f.workspace(t, newRepo(t))
	session := f.decideSession(t, workspace)

	f.restartPlugin(t, workspace)
	f.prompt(t, workspace, session, "after restart")
	f.waitStatus(t, workspace, session, "done")
	var next child
	require.NoError(t, f.run(t, workspace, "agents.handoff", map[string]any{"session": session, "note": "after handoff"}, &next))

	assert.Contains(t, f.promptSent(t, "after restart"), decideText)
	assert.Contains(t, f.promptSent(t, "after handoff"), decideText)
}

func TestPromptExperimentTurnedOffStopsItsTextAndKeepsTheTreesArm(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	workspace := f.workspace(t, newRepo(t))
	session := f.decideSession(t, workspace)
	off := map[string]any{"experiment": "decide", "on": false}
	require.Error(t, f.runAs(t, workspace, session, "agents.prompt-arms", off, nil))

	require.NoError(t, f.run(t, workspace, "agents.prompt-arms", off, nil))
	f.restartPlugin(t, workspace)
	f.prompt(t, workspace, session, "after off")
	f.waitStatus(t, workspace, session, "done")
	kid := f.newChild(t, workspace, session, map[string]any{"prompt": "kid while off"}).Session
	f.waitStatus(t, workspace, kid, "done")

	assert.NotContains(t, f.promptSent(t, "after off"), decideText)
	assert.NotContains(t, f.promptSent(t, "kid while off"), decideText)

	require.NoError(t, f.run(t, workspace, "agents.prompt-arms", map[string]any{"experiment": "decide", "on": true}, nil))
	f.prompt(t, workspace, kid, "kid after on")

	assert.Contains(t, f.promptSent(t, "kid after on"), decideText)
}
