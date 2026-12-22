package agent_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/agents/agent"
	_ "clubmate/plugins/agents/agent/modules"
)

func TestUnknownAgentNamesTheAgents(t *testing.T) {
	err := agent.Unknown("gone")

	assert.ErrorIs(t, err, agent.ErrUnknown)
	assert.EqualError(t, err, `unknown agent "gone", use one of claude, codex`)
}
