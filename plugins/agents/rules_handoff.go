package main

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"strings"
)

var (
	errHandoffRunning    = errors.New("stop the session's running turn before handing it off")
	errHandedOff         = errors.New("the session was already handed off")
	errReviewerHandoff   = errors.New("a gate reviewer can't be handed off: its verdict counts only from its own session")
	errRestrictedHandoff = errors.New("this session can't be handed off: it was started with limits that a new session would not have")
)

func handoffRefused(rec record) error {
	switch {
	case rec.Night != "":
		return errNightHandoff
	case rec.isAside():
		return errAsideHandoff
	case gone(rec):
		return errors.New(goneText(rec))
	case rec.discusses():
		return errDiscussHandoff
	case rec.GateFor != nil:
		return errReviewerHandoff
	case rec.restricted():
		return errRestrictedHandoff
	case turnActive(rec):
		return errHandoffRunning
	case rec.HandoffTo != "":
		return errHandedOff
	}
	return nil
}

func handoffLoses(rec record, queued int) bool {
	return rec.Held != nil || len(rec.Calls) > 0 || len(rec.AskDocs) > 0 || rec.LimitWait != nil || rec.Elsewhere || queued > 0 ||
		len(rec.LandReviews) > 0 || len(rec.HubAsks) > 0 || rec.OpenCount > 0 || rec.ComposerDraft != nil && strings.TrimSpace(rec.ComposerDraft.Text) != ""
}

func heirOf(old record, chain, model, effort string) record {
	var next record
	next.Workspace, next.Worktree, next.RepoPath, next.Agent = old.Workspace, old.Worktree, old.RepoPath, old.Agent
	next.StartModel, next.StartEffort = model, effort
	next.Title, next.TitleSet, next.TitleAsks = old.Title, old.TitleSet, old.TitleAsks

	next.HandoffFrom, next.Chain = old.ID, chain
	next.ParentSession, next.StartedBy = old.ParentSession, old.StartedBy
	next.Root, next.Advisor, next.Fork = cmp.Or(old.Root, old.ID), old.Advisor, old.Fork
	next.Run, next.CronJob, next.Trigger = old.Run, old.CronJob, old.Trigger
	next.Exp, next.Prompts, next.PromptArms = old.Exp, old.Prompts, old.PromptArms

	next.Finish, next.Handoff, next.Notify = old.Finish, old.Handoff, old.Notify
	next.AFK, next.AFKBy, next.AfkConnected = old.AFK, old.AFKBy, slices.Clone(old.AfkConnected)

	next.AskDeclined = slices.Clone(old.AskDeclined)

	next.Bases = slices.Clone(old.Bases)
	next.GateSince, next.GateAt = old.GateSince, old.GateAt

	next.Task, next.ConnectRequests = old.Task, old.ConnectRequests
	next.HubSeen, next.HubPrior, next.HubMissed = maps.Clone(old.HubSeen), hubPriorOf(old), slices.Clone(old.HubMissed)
	return next
}
