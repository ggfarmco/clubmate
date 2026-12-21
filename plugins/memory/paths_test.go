package main

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
)

func (ta *testApp) paths(session string, paths ...string) pathsOut {
	ta.t.Helper()
	var out pathsOut
	require.NoError(ta.t, ta.runVia(cmdid.MemoryPaths, viaAgents, map[string]any{"session": session, "worktree": "/r1", "paths": paths}, &out))
	return out
}

func TestPathFactsMatchGlobAndAreToldOnce(t *testing.T) {
	a := newTestApp(t)
	a.enginePlugin()
	a.write("", writeArgsFor("hook-rule", "path:/r1:plugins/agents/**", "Agents hook rule"))
	a.write("", writeArgsFor("doc-rule", "path:/r1:docs/*.md", "Docs rule"))

	first := a.paths("s1", "/r1/plugins/agents/toolhook/main.go")
	assert.Contains(t, first.Text, "Agents hook rule")
	assert.NotContains(t, first.Text, "Docs rule")
	assert.Empty(t, a.paths("s1", "/r1/plugins/agents/main.go").Text)
	assert.Contains(t, a.paths("s2", "/r1/plugins/agents/main.go").Text, "Agents hook rule")
	assert.Empty(t, a.paths("s1", "/r1/docs/sub/x.md").Text)
}

func TestAtMostThreePathFactsPerEdit(t *testing.T) {
	a := newTestApp(t)
	a.enginePlugin()
	for i := range 5 {
		args := writeArgsFor(fmt.Sprintf("rule-%d", i), "path:/r1:*.go", fmt.Sprintf("Go rule %d", i))
		args["replace"] = false
		a.write("", args)
	}

	assert.Len(t, a.paths("s1", "/r1/a.go").IDs, 3)
	assert.Len(t, a.paths("s1", "/r1/a.go").IDs, 2)
}
