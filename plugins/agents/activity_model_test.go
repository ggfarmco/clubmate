package main

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/agents/agent"
)

func TestEveryAgentHasItsOwnModelMark(t *testing.T) {
	t.Parallel()
	for _, id := range agent.IDs() {
		assert.NotEmpty(t, agentModels[id], id)
	}
}
