package main

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/internal/agentsapi"
)

func TestRoutableOnlyForTheFirstPromptOfATopLevelClaudeSession(t *testing.T) {
	t.Parallel()
	plain := record{Agent: agentClaude}
	cases := map[string]record{
		"codex":     {Agent: "codex"},
		"child":     {Agent: agentClaude, lineage: lineage{ParentSession: "p"}},
		"has kind":  {Agent: agentClaude, Exp: &expTag{Kind: "docs"}},
		"gate":      {Agent: agentClaude, GateFor: &gateFor{}},
		"night":     {Agent: agentClaude, Night: "n"},
		"service":   {Agent: agentClaude, SystemPrompt: "s"},
		"handoff":   {Agent: agentClaude, lineage: lineage{HandoffFrom: "h"}},
		"aside":     {Agent: agentClaude, Aside: &asideInfo{}},
		"graph run": {Agent: agentClaude, Run: &agentsapi.Run{ID: "r"}},
		"cron":      {Agent: agentClaude, CronJob: "cj"},
		"trigger":   {Agent: agentClaude, Trigger: "tr"},
	}
	assert.True(t, routable(plain, "fix it"))
	assert.True(t, routable(record{Agent: agentClaude, Exp: &expTag{Arm: "opus"}}, "fix it"))
	assert.False(t, routable(plain, ""))
	for name, rec := range cases {
		assert.False(t, routable(rec, "fix it"), name)
	}
}
