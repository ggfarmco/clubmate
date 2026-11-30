package modules_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/agents/agent"
	_ "clubmate/plugins/agents/agent/modules"
	"clubmate/plugins/internal/agentsapi"
)

func TestRegisteredAgentsAreTheContractList(t *testing.T) {
	assert.Equal(t, agentsapi.AgentIDs(), agent.IDs())
}
