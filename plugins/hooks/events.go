package main

import (
	"slices"

	"clubmate/plugins/hooks/claudehooks"
	"clubmate/plugins/internal/secretsapi"
)

const (
	groupClaude   = "claude"
	groupClubmate = "clubmate"

	eventCreated  = "worktree-created"
	eventRemoving = "worktree-removing"
	eventProject  = "project-added"
	eventSession  = "session-started"
	eventTurn     = "turn-ended"
	eventLanded   = "branch-landed"

	eventSecretAsked   = secretsapi.HookRequested
	eventSecretUsed    = secretsapi.HookUsed
	eventSecretDenied  = secretsapi.HookDenied
	eventSecretLeak    = secretsapi.HookLeakSeen
	eventSecretChanged = secretsapi.HookChanged
)

type clubEvent struct {
	ID    string
	Name  string
	Topic string

	secret bool
}

var clubEvents = []clubEvent{
	{ID: eventCreated, Name: "Worktree created", Topic: "git.worktree.created"},
	{ID: eventRemoving, Name: "Worktree removing", Topic: "git.worktree.teardown"},
	{ID: eventProject, Name: "Project added", Topic: "workspace.folder.added"},
	{ID: eventSession, Name: "Session started", Topic: "agents.session.started"},
	{ID: eventTurn, Name: "Turn ended", Topic: "agents.turn"},
	{ID: eventLanded, Name: "Branch landed", Topic: "git.landed"},
	{ID: eventSecretAsked, Name: "Secret requested", secret: true},
	{ID: eventSecretUsed, Name: "Secret used", Topic: secretsapi.TopicUsed, secret: true},
	{ID: eventSecretDenied, Name: "Secret denied", Topic: secretsapi.TopicDenied, secret: true},
	{ID: eventSecretLeak, Name: "Secret leak seen", Topic: secretsapi.TopicLeak, secret: true},
	{ID: eventSecretChanged, Name: "Secret changed", Topic: secretsapi.TopicChanged, secret: true},
}

func clubEventByID(id string) (clubEvent, bool) {
	i := slices.IndexFunc(clubEvents, func(e clubEvent) bool { return e.ID == id })
	if i < 0 {
		return clubEvent{}, false
	}
	return clubEvents[i], true
}

func clubEventByTopic(topic string) (clubEvent, bool) {
	i := slices.IndexFunc(clubEvents, func(e clubEvent) bool { return topic != "" && e.Topic == topic })
	if i < 0 {
		return clubEvent{}, false
	}
	return clubEvents[i], true
}

func claudeEvent(name string) bool {
	return slices.Contains(claudehooks.Events, name)
}
