package main

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"time"
)

const (
	handoffPause    = 10 * time.Minute
	handoffPauseMax = 2 * time.Hour
	handoffDoubles  = 4
)

var (
	errHandoffRunning    = errors.New("stop the session's running turn before handing it off")
	errHandedOff         = errors.New("the session was already handed off")
	errReviewerHandoff   = errors.New("a gate reviewer can't be handed off: its verdict counts only from its own session")
	errCardHandoff       = errors.New("this session of a card is closed: the card goes on without it")
	errHandoffSubagents  = errors.New("the session's background subagents still work: hand it off when they finish")
	errRestrictedHandoff = errors.New("this session can't be handed off: it was started with limits that a new session would not have")
)

func (r record) handingOff() bool {
	return r.Handing != "" && r.HandoffTo == ""
}

func (h *handoffSection) handed(done bool) {
	h.Handing = ""
	if done {
		h.HandoffNotes = ""
	}
}

func (h *handoffSection) failed(now time.Time) {
	h.HandoffFails++
	h.HandoffFailedAt = now.UTC()
}

func (h handoffSection) pausedUntil() time.Time {
	if h.HandoffFails == 0 {
		return time.Time{}
	}
	return h.HandoffFailedAt.Add(min(handoffPause<<min(h.HandoffFails-1, handoffDoubles), handoffPauseMax))
}

func workingSubagents(subs map[string]*subagent) int {
	n := 0
	for _, sub := range subs {
		if sub.working() {
			n++
		}
	}
	return n
}

func handoffRefused(rec record) error {
	switch {
	case rec.Night != "":
		return errNightHandoff
	case rec.isAside():
		return errAsideHandoff
	case gone(rec):
		return errors.New(goneText(rec))
	case rec.cardTalk() != nil:
		return errCardTalkHandoff
	case rec.discusses():
		return errDiscussHandoff
	case rec.GateFor != nil:
		return errReviewerHandoff
	case rec.restricted():
		return errRestrictedHandoff
	case turnActive(rec):
		return errHandoffRunning
	case rec.HandoffTo != "", rec.handingOff():
		return errHandedOff
	case rec.Card != nil && rec.closed():
		return errCardHandoff
	}
	return nil
}

func handoffLoses(rec record, queued, subagents int) bool {
	return subagents > 0 || rec.Held != nil || len(rec.Calls) > 0 || len(rec.AskDocs) > 0 || rec.askKeepsOpen(false) || rec.LimitWait != nil || queued > 0 ||
		rec.Card != nil && rec.Asks || len(rec.LandReviews) > 0 || len(rec.HubAsks) > 0 || rec.OpenCount > 0 || len(rec.Returned) > 0 || len(rec.Unsure) > 0
}

func heirOf(old record, chain, model, effort string) record {
	var next record
	next.Workspace, next.Worktree, next.RepoPath, next.Agent = old.Workspace, old.Worktree, old.RepoPath, old.Agent
	next.StartModel, next.StartEffort = model, effort
	next.Title, next.TitleSet, next.TitleAsks = old.Title, old.TitleSet, old.TitleAsks

	if old.ClientStart != nil && old.ClientStart.From != "" {
		next.ClientStart = &startIdentity{From: old.ClientStart.From, Title: old.ClientStart.Title}
	}
	next.HandoffFrom, next.Chain = old.ID, chain
	next.ParentSession, next.StartedBy, next.StartedByPerson = old.ParentSession, old.StartedBy, old.StartedByPerson
	next.Root, next.Fork = cmp.Or(old.Root, old.ID), old.Fork
	next.Run, next.CronJob, next.Trigger, next.Job = old.Run, old.CronJob, old.Trigger, old.Job
	next.Card, next.CardLand = old.Card, old.CardLand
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
