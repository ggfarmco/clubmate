package main

import (
	"slices"

	"clubmate/plugins/hooks/claudehooks"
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
)

type clubEvent struct {
	ID    string
	Name  string
	Topic string
}

var clubEvents = []clubEvent{
	{eventCreated, "Worktree created", "git.worktree.created"},
	{eventRemoving, "Worktree removing", "git.worktree.teardown"},
	{eventProject, "Project added", "workspace.folder.added"},
	{eventSession, "Session started", "agents.session.started"},
	{eventTurn, "Turn ended", "agents.turn"},
	{eventLanded, "Branch landed", "git.landed"},
}

func clubEventByID(id string) (clubEvent, bool) {
	i := slices.IndexFunc(clubEvents, func(e clubEvent) bool { return e.ID == id })
	if i < 0 {
		return clubEvent{}, false
	}
	return clubEvents[i], true
}

func clubEventByTopic(topic string) (clubEvent, bool) {
	i := slices.IndexFunc(clubEvents, func(e clubEvent) bool { return e.Topic == topic })
	if i < 0 {
		return clubEvent{}, false
	}
	return clubEvents[i], true
}

func claudeEvent(name string) bool {
	return slices.Contains(claudehooks.Events, name)
}
