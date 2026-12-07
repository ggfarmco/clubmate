package main_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBoardCardIsDeclinedWithAnAskDocSteerThenShown(t *testing.T) {
	t.Parallel()
	card := askScript(false)
	card["message"] = "Dock name, round 1 (design/dock-brief/round-1.html): which direction?"
	f := start(t, map[string]any{"steering": true, "prompt": []map[string]any{{"elicitation": card}, {"elicitation": card}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)

	f.prompt(t, workspace, session, "go")

	steer := f.waitCall(t, "_session/steering", func(c fakeCall) bool { return strings.Contains(promptText(t, c), "<cm-board>") })
	assert.Contains(t, promptText(t, steer), "round-1.html")
	f.waitStatus(t, workspace, session, "waiting")
	responses := f.calls(t, "elicitation_response")
	require.Len(t, responses, 1)
	assert.JSONEq(t, `{"action":"decline"}`, string(responses[0].Params))
}
