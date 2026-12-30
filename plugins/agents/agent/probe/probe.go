// Package probe is an agent for tests. It shows that a new harness needs only its adapter: no plugin and no client knows its name.
package probe

import (
	"context"
	"errors"

	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/agent/acpconn"
)

const (
	ID = "probe"
	// Arg makes the fake agent play the probe.
	Arg = "--probe"

	sessionEnv = "CLUBMATE_AGENT_SESSION"
)

var errNoCommand = errors.New("the probe agent runs only in tests: " + agent.CommandEnv(ID) + " names its program")

// Agent has no optional ability: it can't hold a discussion, review, have asides or limit its tool calls.
type Agent struct{}

func (Agent) ID() string         { return ID }
func (Agent) Label() string      { return "Probe" }
func (Agent) Bin() string        { return "fakeagent" }
func (Agent) Scope() agent.Scope { return agent.PerSession }
func (Agent) Auth() agent.Auth   { return agent.Auth{} }

func (Agent) Launch(_ context.Context, in agent.LaunchInput) (agent.Launch, error) {
	if in.Command == "" {
		return agent.Launch{}, errNoCommand
	}
	env := in.Env
	for k, v := range in.SessionEnv {
		env = append(env, k+"="+v)
	}
	return agent.Launch{Connect: acpconn.New, Argv: []string{in.Command, Arg}, Env: env}, nil
}

func (Agent) Session(in agent.SessionInput) agent.SessionParams {
	p := agent.SessionParams{McpEnv: map[string]string{sessionEnv: in.RecordID}}
	if in.SystemText != "" {
		p.Start = acpconn.Start{SystemPrompt: acp.AppendSystemPrompt(in.SystemText)}
	}
	return p
}
