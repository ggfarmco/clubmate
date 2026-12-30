package main

import (
	"strings"

	"clubmate/plugins/internal/agentsapi"
)

// modelDefault is Claude's own choice, which it does not tell.
const modelDefault = "default"

// endedBy reports whether a good turn proves that the limit is over. It must be of the same account and of the model that was refused.
func (l runtimeLimit) endedBy(s *agentsapi.Served) bool {
	if s == nil || !s.Since.After(l.Since) || l.Limit.Account != "" && s.Account != l.Limit.Account {
		return false
	}
	if l.Limit.Refused != "" {
		return strings.EqualFold(l.Limit.Refused, s.Model)
	}
	return l.Limit.Stops(s.Model)
}

func (l runtimeLimit) over() bool {
	return l.endedBy(l.Served)
}

// holds reports whether the limit stops a run of the model on the account. What is not known is held: an empty model, an empty account and a limit from before the quotas.
func (l runtimeLimit) holds(model, account string) bool {
	if l.Limit.Account != "" && account != "" && l.Limit.Account != account {
		return false
	}
	return model == "" || l.Limit.Quota == "" || l.Limit.Stops(model)
}

// runModel is the model that a run starts on. It is empty when only the agent knows it, and then each limit holds the run.
func runModel(model, byDefault string) string {
	if model == "" {
		model = byDefault
	}
	if model == modelDefault {
		return ""
	}
	return model
}

// key is where the limit is stored. The id of a quota has the account in it, so two accounts do not overwrite each other.
func (l runtimeLimit) key() string {
	if l.Limit.Quota == "" {
		return l.Limit.Runtime
	}
	return l.Limit.Runtime + "/" + l.Limit.Quota
}

func (l runtimeLimit) keeps(next runtimeLimit) bool {
	if l.over() {
		return next.endedBy(l.Served)
	}
	return l.Until.After(next.Until) || l.same(next) || l.Until.Equal(next.Until) && next.Since.Before(l.Since)
}

func (l runtimeLimit) same(o runtimeLimit) bool {
	return l.Until.Equal(o.Until) && l.Limit.Same(o.Limit) && l.Limit.Quota == o.Limit.Quota && l.Since.Equal(o.Since)
}

// replaces reports whether the new refusal of a session ends its old limit. A refusal on another account says nothing about the old one.
func (l runtimeLimit) replaces(old runtimeLimit) bool {
	return l.key() != old.key() && l.Limit.Account == old.Limit.Account
}
