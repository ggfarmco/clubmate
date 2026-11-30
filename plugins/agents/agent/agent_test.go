package agent_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/agents/agent"
	"clubmate/plugins/internal/agentsapi"
)

type stub struct{ id string }

func (s stub) ID() string       { return s.id }
func (s stub) Label() string    { return s.id }
func (s stub) Bin() string      { return s.id }
func (stub) Scope() agent.Scope { return agent.PerSession }
func (stub) Launch(context.Context, agent.LaunchInput) (agent.Launch, error) {
	return agent.Launch{}, nil
}
func (stub) Auth() agent.Auth                               { return agent.Auth{} }
func (stub) Session(agent.SessionInput) agent.SessionParams { return agent.SessionParams{} }

type featured struct{ stub }

func (featured) CallGates() {}
func (featured) Advisor()   {}
func (featured) Asides()    {}

func TestCanFollowsInterfaces(t *testing.T) {
	assert.Equal(t, agentsapi.Can{Finish: true}, agent.Can(stub{id: "plain"}))
	assert.Equal(t, agentsapi.Can{CallGates: true, Advisor: true, Aside: true, Finish: true}, agent.Can(featured{stub{id: "rich"}}))
}

func TestRegistryOrder(t *testing.T) {
	agent.Register(stub{id: "codex"})
	agent.Register(stub{id: "claude"})
	assert.Equal(t, []string{"claude", "codex"}, agent.IDs())
}
