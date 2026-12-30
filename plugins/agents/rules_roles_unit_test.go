package main

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/agents/internal/roles"
	"clubmate/plugins/internal/agentsapi"
)

func TestAStepWithoutAnAgentTakesTheAgentOfItsRole(t *testing.T) {
	t.Parallel()
	options := func(values ...string) (out []agentsapi.Option) {
		for _, v := range values {
			out = append(out, agentsapi.Option{Value: v})
		}
		return out
	}
	claude := catalogEntry{Models: options("opus", "fable", "sonnet"), Efforts: options("low", "high")}
	codex := catalogEntry{Models: options("gpt-6.3-astra"), Efforts: options("low", "ultra")}
	byClaude := roles.Choice{Agent: agentClaude, Model: "opus", Effort: "low"}
	byCodex := roles.Choice{Agent: "codex", Model: "gpt-6.3-astra", Effort: "low"}
	for _, tc := range []struct {
		name       string
		step, role roles.Choice
		cat        catalogEntry
		known      bool
		want       roles.Choice
		asked      string
	}{
		{"names its agent", roles.Choice{Agent: agentClaude, Model: "opus", Effort: "high"}, byCodex, codex, true, roles.Choice{Agent: agentClaude, Model: "opus", Effort: "high"}, ""},
		{"names only its agent", roles.Choice{Agent: agentClaude}, byCodex, codex, true, roles.Choice{Agent: agentClaude}, ""},
		{"names nothing", roles.Choice{}, byCodex, codex, true, byCodex, ""},
		{"model in the catalog", roles.Choice{Model: "gpt-6.3-astra", Effort: "ultra"}, byCodex, codex, true, roles.Choice{Agent: "codex", Model: "gpt-6.3-astra", Effort: "ultra"}, ""},
		{"model not in the catalog", roles.Choice{Model: "gpt-9", Effort: "ultra"}, byCodex, codex, true, byCodex, "gpt-9"},
		{"effort alone", roles.Choice{Effort: "ultra"}, byCodex, codex, true, roles.Choice{Agent: "codex", Model: "gpt-6.3-astra", Effort: "ultra"}, ""},
		{"effort alone that the agent lacks", roles.Choice{Effort: "max"}, byCodex, codex, true, byCodex, ""},
		{"catalog unknown", roles.Choice{Model: "gpt-6-luna", Effort: "ultra"}, byCodex, catalogEntry{}, false, byCodex, "gpt-6-luna"},
		{"catalog unknown, the model of the role", roles.Choice{Model: "opus", Effort: "high"}, byClaude, catalogEntry{}, false, byClaude, ""},
		{"opus-review and test-review on Claude", roles.Choice{Model: "opus"}, byClaude, claude, true, roles.Choice{Agent: agentClaude, Model: "opus"}, ""},
		{"fable-review on Claude", roles.Choice{Model: "fable"}, byClaude, claude, true, roles.Choice{Agent: agentClaude, Model: "fable"}, ""},
		{"opus-review and test-review on Codex", roles.Choice{Model: "opus"}, byCodex, codex, true, byCodex, "opus"},
		{"fable-review on Codex", roles.Choice{Model: "fable"}, byCodex, codex, true, byCodex, "fable"},
	} {
		got, asked := stepAgent(tc.step, tc.role, tc.cat, tc.known)
		assert.Equal(t, tc.want, got, tc.name)
		assert.Equal(t, tc.asked, asked, tc.name)
	}
}

func TestAPromptGoesToAnotherProviderOnlyWhenThePersonPickedIt(t *testing.T) {
	t.Parallel()
	auto := func(string) (string, string) { return "small", "" }
	for _, tc := range []struct {
		name    string
		chosen  roles.Choice
		session string
		want    string
	}{
		{"auto, Codex session", roles.Choice{}, "codex", "codex"},
		{"auto, Claude session", roles.Choice{}, agentClaude, agentClaude},
		{"kept Claude, Codex session", roles.Choice{Agent: agentClaude, Kept: true}, "codex", ""},
		{"kept Claude, Claude session", roles.Choice{Agent: agentClaude, Kept: true}, agentClaude, agentClaude},
		{"picked Claude, Codex session", roles.Choice{Agent: agentClaude}, "codex", agentClaude},
	} {
		by := rolePick(tc.chosen, tc.session, auto)
		got := ""
		if routable(record{coreSection: coreSection{Agent: tc.session}}, "fix it", by) {
			got = by.Agent
		}
		assert.Equal(t, tc.want, got, tc.name)
	}
}
