package modules

import (
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/agent/claude"
	"clubmate/plugins/agents/agent/codex"
)

func init() {
	agent.Register(claude.New())
	agent.Register(codex.New())
}
