package main_test

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"slices"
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

func (f *fixture) fixChild(t *testing.T, workspace, parent string, rca bool) (string, string) {
	t.Helper()
	for i := range 64 {
		prompt := fmt.Sprintf("fix task %d.", i)
		kid := f.newChild(t, workspace, parent, map[string]any{"prompt": prompt, "kind": "fix"}).Session
		if pickedArm(kid, "rca") == rca {
			return kid, prompt
		}
	}
	require.FailNow(t, "no fix child got the wanted rca arm")
	return "", ""
}

func (f *fixture) promptSent(t *testing.T, text string) string {
	t.Helper()
	return string(f.waitCall(t, "session/prompt", func(c fakeCall) bool { return strings.Contains(string(c.Params), text) }).Params)
}

func TestPromptArmGoesToTheChildAndItsTextToTheAgent(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	workspace := f.workspace(t, newRepo(t))
	parent := f.decideSession(t, workspace)
	f.prompt(t, workspace, parent, "orchestrate")
	f.waitStatus(t, workspace, parent, "done")

	kid := f.newChild(t, workspace, parent, map[string]any{"prompt": "kid task"}).Session

	assert.Contains(t, f.promptSent(t, "kid task"), decideText)
	row := f.outcome(t, workspace, kid, func(r outcomeRow) bool { return r.PromptArms != nil })
	assert.Equal(t, map[string]string{"decide": "decide"}, row.PromptArms)
	type treeSum struct {
		Experiment string `json:"experiment"`
		Variant    string `json:"variant"`
		Trees      int    `json:"trees"`
	}
	var out struct {
		PromptTrees []treeSum `json:"promptTrees"`
	}
	require.NoError(t, f.run(t, workspace, "agents.outcomes", map[string]any{}, &out))
	i := slices.IndexFunc(out.PromptTrees, func(s treeSum) bool { return s.Experiment == "decide" })
	require.GreaterOrEqual(t, i, 0)
	assert.Equal(t, treeSum{"decide", "decide", 1}, out.PromptTrees[i])
}

func TestKindScopedPromptArmGoesOnlyToAChildOfThatKind(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)

	kid, prompt := f.fixChild(t, workspace, parent, true)
	other := f.newChild(t, workspace, parent, map[string]any{"prompt": "feature task", "kind": "feature"}).Session

	assert.Contains(t, f.promptSent(t, prompt), rcaText)
	assert.NotContains(t, f.promptSent(t, "feature task"), rcaText)
	assert.Equal(t, "rca", f.outcome(t, workspace, kid, func(r outcomeRow) bool { return r.PromptArms != nil }).PromptArms["rca"])
	assert.NotContains(t, f.outcome(t, workspace, other, func(r outcomeRow) bool { return r.PromptArms != nil }).PromptArms, "rca")
}

func TestSessionUnitPromptArmIsPickedForEachSession(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	workspace := f.workspace(t, newRepo(t))
	var parent child
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"kind": "fix"}, &parent))

	kid, _ := f.fixChild(t, workspace, parent.Session, !pickedArm(parent.Session, "rca"))

	row := f.outcome(t, workspace, kid, func(r outcomeRow) bool { return r.PromptArms != nil })
	assert.Equal(t, pickedArm(kid, "rca"), row.PromptArms["rca"] == "rca")
	assert.Contains(t, row.PromptArms, "rca")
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
