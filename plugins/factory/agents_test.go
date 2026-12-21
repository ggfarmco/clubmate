package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTrialRefusesAnUnusableRuntime(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.fx.Set(func(f *fakeExecutor) {
		f.Rts = []RuntimeInfo{{Name: runtimeClaude, Usable: true}, {Name: runtimeCodex, Usable: false, Why: "this repo has Tool call gates"}}
	})
	e.agent(agentWriteArgs{Name: "Codex QA", Roles: []string{"QA"}, Runtime: new(runtimeCodex)})
	e.fill(b, "analyst", "model:codex/gpt-5.5")

	out, err := trialCommand(e.a, t.Context(), userCmd(boardArgs{Board: b.ID}), boardArgs{Board: b.ID})
	require.NoError(t, err)

	assert.Contains(t, out.(trialReply).Items, TrialItem{Step: "qa", Problem: "Codex QA runs on codex, which cannot run here: this repo has Tool call gates"})
	assert.Contains(t, out.(trialReply).Items, TrialItem{Step: "analyst", Problem: "gpt-5.5 (model) runs on codex, which cannot run here: this repo has Tool call gates"})
	_, err = agentWriteCommand(e.a, t.Context(), agentCmd(nil), agentWriteArgs{Name: "GLM", Roles: []string{"QA"}, Runtime: new("glm")})
	require.EqualError(t, err, `invalid_params: runtime "glm" is not known here; known: claude, codex`)
}
