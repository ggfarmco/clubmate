package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/internal/limits"
	"clubmate/plugins/internal/agentsapi"
)

func TestASessionWaitsForItsOwnQuota(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 15, 20, 0, 0, 0, time.UTC)
	quota := func(agent, limit, name string, used int, in time.Duration) agentsapi.Quota {
		return agentsapi.Quota{ID: limits.QuotaID(agent, "acc", limit), Provider: agent, AccountID: "acc", Name: name, Windows: []agentsapi.Window{{Minutes: 300, Used: &used, ResetsAt: now.Add(in)}}}
	}
	full := []agentsapi.Quota{quota("claude", "", "", 100, time.Hour), quota("codex", "", "", 100, 3*time.Hour)}
	spark := []agentsapi.Quota{quota("codex", "", "", 10, time.Hour), quota("codex", "spark", "GPT-6 Spark", 100, 5*time.Hour)}
	const text = "You've hit your limit"
	for name, tc := range map[string]struct {
		agent, title, id, model string
		typed                   bool
		quotas                  []agentsapi.Quota
		in                      time.Duration
		limit                   string
		models                  []string
	}{
		"Claude takes the reset of Claude":              {"claude", text, "opus", "Opus 5.6", false, full, time.Hour, "", nil},
		"Codex takes the reset of Codex":                {"codex", "stopped", "gpt-6-astra", "6 Astra", true, full, 3 * time.Hour, "", nil},
		"Codex does not take the reset of Claude":       {"codex", text, "gpt-6-astra", "6 Astra", true, full[:1], 0, "", nil},
		"the text comes first":                          {"claude", "You've hit your weekly limit · resets 10pm (UTC)", "opus", "Opus 5.6", false, full, 2 * time.Hour, "", nil},
		"a limit of one Claude model":                   {"claude", "You've hit your Fable limit · resets 10pm (UTC)", "fable", "Fable 5.2", false, full, 2 * time.Hour, "fable", []string{"fable", "Fable 5.2"}},
		"a spend limit holds each model":                {"claude", "You've hit your monthly spend limit · resets 10pm (UTC)", "fable", "Fable 5.2", false, full, 2 * time.Hour, "", nil},
		"a named Codex quota holds the refused model":   {"codex", text, "gpt-6-spark", "6 Spark", true, spark, 5 * time.Hour, "spark", []string{"gpt-6-spark", "6 Spark"}},
		"both used up: the main one, it holds them all": {"codex", text, "gpt-6-spark", "6 Spark", true, append(full[1:2:2], spark[1]), 3 * time.Hour, "", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			plan := planLimit(limitFacts{
				failure: turnFailure{kind: failureQuota, title: tc.title, typed: tc.typed},
				refused: refusedTurn{agent: tc.agent, account: "acc", modelID: tc.id, model: tc.model, quotas: tc.quotas}, at: now, now: now, margin: limitMargin,
			})
			if tc.in == 0 {
				assert.Nil(t, plan.wait)
				return
			}
			require.NotNil(t, plan.wait)
			assert.Equal(t, now.Add(tc.in), plan.wait.Reset.UTC())
			assert.Equal(t, agentsapi.LimitOf{Quota: limits.QuotaID(tc.agent, "acc", tc.limit), Account: "acc", Models: tc.models, Refused: tc.model}, plan.wait.LimitOf)

			assert.Equal(t, limitNotDue, limitMoveOf(*plan.wait, limitJobFacts{Known: true}, now.Add(tc.in)), "the reset of another quota is not its time")
			assert.Equal(t, limitGoOn, limitMoveOf(*plan.wait, limitJobFacts{Known: true}, plan.wait.At))
			closed := record{coreSection: coreSection{Status: statusClosed}}
			assert.False(t, closed.restsOnLimit(false), "a closed session does not wake")
		})
	}
}
