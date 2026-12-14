package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSharedProcessOfOneWorkspaceIsOnePerWorktree(t *testing.T) {
	t.Parallel()
	a := record{ID: "s1", Agent: agentClaude, Workspace: "w", Worktree: "/repo/a"}
	b := record{ID: "s2", Agent: agentClaude, Workspace: "w", Worktree: "/repo/b"}

	assert.NotEqual(t, procKey(a), procKey(b))
}
