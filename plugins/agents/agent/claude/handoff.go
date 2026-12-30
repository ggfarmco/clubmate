package claude

import "clubmate/plugins/agents/agent"

const contextTokens = 250_000

func (Agent) ContextEnd() (tokens, percent int) { return contextTokens, 0 }

func (Agent) OwnMode() string { return "default" }

func (Agent) Breadths() []agent.ModeBreadth {
	return []agent.ModeBreadth{
		{ID: "plan", Breadth: agent.Reads},
		{ID: "default", Breadth: agent.AsksAll},
		{ID: "dontAsk", Breadth: agent.AsksAll},
		{ID: "acceptEdits", Breadth: agent.Edits},
		{ID: "auto", Breadth: agent.Edits},
		{ID: "bypassPermissions", Breadth: agent.AsksNot},
	}
}
