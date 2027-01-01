package main

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"clubmate/plugins/internal/agentsapi"
)

const (
	sessionError   = "error"
	sessionRunning = "running"
)

var sessionStates = map[string]string{"done": "turn done", sessionError: "failed"}

type roster struct {
	list    map[string]agentsapi.Session
	known   bool
	refresh func(id string) (map[string]agentsapi.Session, bool)
}

func (b *backlog) roster(ctx context.Context, workspaceID string) *roster {
	list, known := b.live.all(ctx, workspaceID)
	return &roster{list: list, known: known, refresh: func(id string) (map[string]agentsapi.Session, bool) {
		gone := b.live.stale(ctx, workspaceID, id)
		list, ok := b.live.all(ctx, workspaceID)
		_, found := list[id]
		return list, ok && (gone || found)
	}}
}

func (r *roster) find(id string) (agentsapi.Session, bool) {
	s, found := r.list[id]
	if !found && r.known && r.refresh != nil {
		r.list, r.known = r.refresh(id)
		r.refresh = nil
		s, found = r.list[id]
	}
	return s, found && s.Closed() || !found && r.known
}

func (b *backlog) ownerLabels(ctx context.Context, workspaceID string, current *Task, live *roster) map[string]owner {
	ids := map[string]bool{}
	if current != nil {
		for _, m := range ownerHistory(*current) {
			ids[m.Owner] = true
		}
		ids[current.ClaimedBy], ids[current.LastClaimedBy], ids[current.CreatedBy], ids[current.EditedBy] = true, true, true, true
		if current.Discussion != nil {
			ids[current.Discussion.Session] = true
		}
		delete(ids, "")
	}
	owners := make(map[string]owner, len(ids))
	for id := range ids {
		if !strings.HasPrefix(id, sessionPfx) {
			owners[id] = owner{label: b.nameOwner(ctx, workspaceID, id)}
			continue
		}
		owners[id] = ownerOf(live, id)
	}
	return owners
}

func (b *backlog) rowOwners(ctx context.Context, workspaceID string, tasks []Task, live *roster) map[string]owner {
	owners := map[string]owner{}
	for _, t := range tasks {
		switch {
		case t.Status != statusInProgress:
		case strings.HasPrefix(t.ClaimedBy, sessionPfx):
			owners[t.ClaimedBy] = ownerOf(live, t.ClaimedBy)
		case heldByPerson(t.ClaimedBy):
			owners[t.ClaimedBy] = owner{label: b.nameOwner(ctx, workspaceID, t.ClaimedBy)}
		}
	}
	return owners
}

func ownerOf(live *roster, id string) owner {
	s, stale := live.find(id)
	o := owner{session: true, stale: stale, agent: s.Agent, status: s.Status, needsYou: s.NeedsYou}
	if failure := failureOf(s); failure != sessionError {
		o.failure = failure
	}
	title := s.Title
	if s.Run != nil {
		o.run, o.runTitle = s.Run.ID, s.Run.Title
		title = cmp.Or(s.Run.Title+" · "+s.Title, title)
	}
	o.label = ownerLabel(id, title, o.stale)
	if !o.stale {
		o.state = cmp.Or(sessionStates[s.Status], s.Status)
		switch failure := failureOf(s); {
		case s.Status == sessionRunning && s.Turns > 0:
			o.state += fmt.Sprintf(" · turn %d", s.Turns)
		case failure != "" && failure != sessionError:
			o.state += " · " + failure
		}
		if s.NeedsYou {
			o.state = "needs you"
		}
	}
	return o
}

func (b *backlog) fromSession(ctx context.Context, workspaceID, caller string) bool {
	if caller == "" {
		return false
	}
	return b.live.maybeSession(ctx, workspaceID, caller)
}
