package main_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

func TestAgentStopNamesItsSessionAfterARestart(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"permission": permissionScript()}}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	require.NoError(t, f.runAs(t, workspace, parent, "agents.rename", map[string]any{"title": "Lead"}, nil))
	kid := f.newChild(t, workspace, parent, map[string]any{"prompt": "go"}).Session
	f.waitStatus(t, workspace, kid, "waiting")
	named := func(n sdui.Node) bool {
		return slices.ContainsFunc(cardsOf(n, "text"), func(c sdui.Node) bool { return c.Props["text"] == "Turn 1 · Stopped by Lead" })
	}

	require.NoError(t, f.runAs(t, workspace, parent, "agents.cancel", map[string]any{"session": kid}, nil))

	f.waitStatus(t, workspace, kid, "done")
	f.h.Event(t, workspace, "agents.sidebar", kid, "select", kid)
	f.h.WaitSlot(t, workspace, "agents.main", named)

	f.restartPlugin(t, workspace)

	f.h.Event(t, workspace, "agents.sidebar", kid, "select", kid)
	f.h.WaitSlot(t, workspace, "agents.main", named)
	assert.Equal(t, "cancelled", f.transcript(t, workspace, kid).Turns[0].StopReason)
}
