package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
)

func (ta *testApp) paths(session string, paths ...string) pathsOut {
	ta.t.Helper()
	var out pathsOut
	require.NoError(ta.t, ta.runVia(cmdid.MemoryPaths, viaAgents, map[string]any{"in": testWS, "session": session, "worktree": "/r1", "paths": paths}, &out))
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

func TestGlobAnyDepthSegments(t *testing.T) {
	for _, tt := range []struct {
		glob, rel string
		want      bool
	}{
		{"**/x.go", "x.go", true},
		{"**/x.go", "a/b/x.go", true},
		{"a/**/x.go", "a/x.go", true},
		{"a/**/x.go", "a/b/c/x.go", true},
		{"a/**/x.go", "a/x.go/y", false},
		{"a/**", "a", true},
		{"**", "a/b", true},
		{"a/**/**/x.go", "a/x.go", true},
		{"**/a/b", "a/a/b", true},
	} {
		assert.Equal(t, tt.want, matchGlob(tt.glob, tt.rel), "%s against %s", tt.glob, tt.rel)
	}
}

func TestGlobWithManyAnyDepthsEndsInTime(t *testing.T) {
	glob, rel := strings.Repeat("**/a/", 12)+"b", strings.Repeat("a/", 60)+"c"
	done := make(chan bool, 1)

	go func() { done <- matchGlob(glob, rel) }()

	select {
	case got := <-done:
		assert.False(t, got)
	case <-time.After(testutil.Timeout(5 * time.Second)):
		t.Fatal("matchGlob did not end: its time is exponential in the number of ** in the glob")
	}
}
