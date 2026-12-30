package main

import (
	"cmp"
	"strings"

	"clubmate/plugins/agents/internal/limits"
	"clubmate/plugins/internal/agentsapi"
)

// refusedTurn is what is known about a turn that a limit stopped.
type refusedTurn struct {
	agent   string
	account string
	modelID string
	model   string
	quotas  []agentsapi.Quota
}

// quotaBy tells which quota refused the turn, named as the refusal names it. Models stays empty when the quota holds each model.
func (t refusedTurn) quotaBy(name string) (agentsapi.LimitOf, agentsapi.Quota) {
	models := nonEmpty(t.modelID, t.model)
	out := agentsapi.LimitOf{Account: t.account, Refused: cmp.Or(t.model, t.modelID)}
	if l := (agentsapi.Limit{Name: name}); l.NamesModel() && (l.Stops(t.modelID) || l.Stops(t.model)) {
		out.Quota, out.Models = limits.QuotaID(t.agent, t.account, strings.ToLower(name)), models
		return out, agentsapi.Quota{}
	}
	q, all := limits.Refused(t.quotas, t.agent, t.account, models)
	out.Quota = q.ID
	if !all {
		out.Models = models
	}
	return out, q
}
