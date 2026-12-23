package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAgentCallsNeverDiscard(t *testing.T) {
	t.Parallel()
	app := call{args: worktreeArgs{Discard: true}, via: discardPlugin}
	assert.NoError(t, app.costRefused())
	step := call{args: worktreeArgs{Left: true}, via: discardPlugin, agentCall: true}
	assert.ErrorIs(t, step.costRefused(), errDiscardRefused)
}
