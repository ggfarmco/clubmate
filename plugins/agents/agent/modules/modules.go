package modules

import (
	"os"

	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/agent/claude"
	"clubmate/plugins/agents/agent/codex"
	"clubmate/plugins/agents/agent/probe"
)

func init() {
	agent.Register(claude.New())
	agent.Register(codex.Direct{})
	if os.Getenv(agent.CommandEnv(probe.ID)) != "" {
		agent.Register(probe.Agent{})
	}
}
