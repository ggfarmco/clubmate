package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
)

func (ta *testApp) block(worktree string) blockOut {
	ta.t.Helper()
	var out blockOut
	require.NoError(ta.t, ta.runVia(cmdid.MemoryBlock, viaAgents, map[string]any{"session": "agt_1", "worktree": worktree}, &out))
	return out
}

func (ta *testApp) enginePlugin() {
	ta.t.Helper()
	require.NoError(ta.t, ta.run(cmdid.MemoryEngine, "", map[string]any{"engine": "plugin"}, nil))
}

func TestBlockNeverCutsRules(t *testing.T) {
	a := newTestApp(t)
	a.enginePlugin()
	for i := range 40 {
		args := writeArgsFor(fmt.Sprintf("rule-%02d", i), "repo:/r1", fmt.Sprintf("Rule %d", i))
		args["type"], args["replace"], args["description"] = "feedback", false, fmt.Sprintf("Rule %d %s", i, strings.Repeat("x", 250))
		a.write("", args)
	}
	a.write("", writeArgsFor("other", "repo:/r1", "Other fact"))

	out := a.block("/r1")
	assert.Len(t, out.IDs, 40)
	assert.Contains(t, out.Text, "Rule 39")
	assert.NotContains(t, out.Text, "Often used:")
	assert.Greater(t, out.Tokens, blockBudget)
}

func TestBlockFillsWithMostReadFacts(t *testing.T) {
	a := newTestApp(t)
	a.enginePlugin()
	a.write("", writeArgsFor("quiet", "repo:/r1", "Quiet fact"))
	loud := a.write("", writeArgsFor("loud", "repo:/r1", "Loud fact"))
	a.write("", writeArgsFor("elsewhere", "repo:/r2", "Elsewhere fact"))
	for range 3 {
		require.NoError(t, a.run(cmdid.MemoryGet, "", map[string]any{"id": loud.Fact.ID}, nil))
	}

	out := a.block("/r1")
	assert.Less(t, strings.Index(out.Text, "- loud:"), strings.Index(out.Text, "- quiet:"))
	assert.NotContains(t, out.Text, "Elsewhere")
	assert.Contains(t, out.Text, "memory_search")
}

func TestBlockEmptyWhileEngineFiles(t *testing.T) {
	a := newTestApp(t)
	a.write("", writeArgsFor("k", "user", "Title"))
	assert.Empty(t, a.block("/r1").Text)
}

func TestBlockRefusesAgentCaller(t *testing.T) {
	a := newTestApp(t)
	args := map[string]any{"session": "agt_1", "worktree": "/r1"}
	require.ErrorIs(t, a.run(cmdid.MemoryBlock, "agt_1", args, nil), errPluginOnly)
	require.ErrorIs(t, a.run(cmdid.MemoryBlock, "", args, nil), errPluginOnly)
	require.ErrorIs(t, a.runVia(cmdid.MemoryBlock, viaFactory, args, nil), errPluginOnly)
}
