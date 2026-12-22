package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLateRefreshDoesNotReplaceANewerMemoryState(t *testing.T) {
	t.Parallel()
	on := memoryEngine{Workspaces: []memoryWorkspace{{ID: "ws", Engine: memoryEnginePlugin}}, PathRepos: []string{}}
	a := &app{mem: on, stateDir: t.TempDir()}
	a.host = scriptedHost(t, func(method, _ string) any {
		if method != "command.run" {
			return nil
		}
		raw, _ := json.Marshal(on)
		a.memoryChanged(t.Context(), raw)
		return memoryEngine{Workspaces: []memoryWorkspace{}, PathRepos: []string{}}
	})

	a.refreshMemoryEngine(t.Context())

	assert.True(t, a.memoryOn("ws"))
}

func TestCompactedSessionOfAWorkspaceThatIsOffGetsNoBlock(t *testing.T) {
	t.Parallel()
	calls := 0
	a := &app{stateDir: t.TempDir(), mem: memoryEngine{Workspaces: []memoryWorkspace{{ID: "on", Engine: memoryEnginePlugin}}}}
	a.host = scriptedHost(t, func(string, string) any {
		calls++
		return memoryBlockReply{Text: "block"}
	})
	assert.Empty(t, a.memoryBlock(t.Context(), record{ID: "s", Workspace: "off", MemoryBlockTurn: 1}, true))
	assert.Zero(t, calls)
	assert.Equal(t, "block", a.memoryBlock(t.Context(), record{ID: "s", Workspace: "on", MemoryBlockTurn: 1}, true))
}
