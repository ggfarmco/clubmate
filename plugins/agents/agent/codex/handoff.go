package codex

import "clubmate/plugins/agents/agent"

// contextPercent leaves room before Codex shortens the context by itself.
const contextPercent = 80

func (Agent) ContextEnd() (tokens, percent int) { return 0, contextPercent }

func (Agent) OwnMode() string { return modeAuto }

// Breadths counts the read-only mode as one that asks: Codex may change files in it after a yes.
func (Agent) Breadths() []agent.ModeBreadth {
	return []agent.ModeBreadth{
		{ID: modeReadOnly, Breadth: agent.AsksAll},
		{ID: "workspace-write", Breadth: agent.Edits},
		{ID: modeAuto, Breadth: agent.Edits},
		{ID: "agent-full-access", Breadth: agent.AsksNot},
	}
}
