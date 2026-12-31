package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/backlogapi"
	"clubmate/plugins/internal/cardcall"
	"clubmate/plugins/internal/coalesce"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/wikiapi"
)

var quietChanges = []string{agentsapi.ChangeUsage, agentsapi.ChangeLinks, agentsapi.ChangeTalk}

type liveness interface {
	invalidate(workspaceID string)
	invalidateAll()
	drop(workspaceID string)
	stale(ctx context.Context, workspaceID, owner string) bool
	ancestor(ctx context.Context, workspaceID, ancestor, owner string) bool
	all(ctx context.Context, workspaceID string) (map[string]agentsapi.Session, bool)
	session(ctx context.Context, workspaceID, id string) (agentsapi.Session, bool)
	maybeSession(ctx context.Context, workspaceID, id string) bool
}

type backlog struct {
	store   *store
	live    liveness
	h       *pluginsdk.Host
	people  *pluginsdk.People
	mu      sync.Mutex
	spaces  map[string]bool
	renders coalesce.Keyed
	boards  map[string]*boardState
	owed    map[string]bool
	cards   cardcall.Cards
	wiki    coalesce.Lists[string, wikiPage]
}

type changedEvent struct {
	Workspace string `json:"workspace"`
	ID        int    `json:"id"`
	Kind      string `json:"kind"`
}

func newBacklog() *backlog {
	b := &backlog{store: &store{}, spaces: map[string]bool{}, boards: map[string]*boardState{}, owed: map[string]bool{}}
	b.store.sight = b.sight
	return b
}

func main() {
	b := newBacklog()
	pluginsdk.Main(pluginsdk.Plugin{Init: b.init, Command: b.command, BusEvent: b.busEvent})
}

func (b *backlog) init(ctx context.Context, h *pluginsdk.Host) error {
	b.h, b.cards.Host = h, h
	b.store.h = h
	b.people = h.NewPeople(b.redraw)
	b.live = &sessions{h: h}
	b.addRoutes(h)
	ready, err := h.Publish(ctx, h.PluginID()+".ready", nil)
	if err != nil {
		return err
	}
	for _, topic := range []string{contract.TopicPeopleChanged, "workspace.*", "agents.*", pluginChangedTopic, factoryapi.TopicReady, factoryapi.TopicRefsChanged, wikiapi.TopicChanged, wikiapi.TopicReady} {
		if _, err = h.Subscribe(ctx, topic, ready.Seq); err != nil {
			return err
		}
	}
	go b.catchUp(context.WithoutCancel(ctx))
	return nil
}

func (b *backlog) busEvent(ctx context.Context, _ *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	if strings.HasPrefix(ev.Topic, "agents.") {
		b.agentsEvent(ctx, ev)
		return
	}
	if ev.Topic == contract.TopicPeopleChanged {
		logError(ev.Topic, b.people.Changed(ev))
		return
	}
	b.cardsEvent(ctx, ev)
	b.wikiEvent(ctx, ev)
	if ev.Topic == pluginChangedTopic {
		b.pluginEvent(ctx, ev)
		return
	}
	if ev.Topic != contract.TopicWorkspaceDeleted {
		return
	}
	var p contract.WorkspaceDeleted
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		logError(ev.Topic, err)
		return
	}
	b.live.drop(p.Workspace)
	b.cards.Forget(p.Workspace)
	b.wiki.Forget(func(id string) bool { return id == p.Workspace })
	b.mu.Lock()
	delete(b.boards, p.Workspace)
	delete(b.spaces, p.Workspace)
	b.mu.Unlock()
	logError("drop "+p.Workspace, b.store.dropWorkspace(ctx, p.Workspace))
}

func (b *backlog) agentsEvent(ctx context.Context, ev pluginsdk.Event) {
	if ev.Topic == agentsapi.TopicReady {
		b.live.invalidateAll()
		b.catchUp(ctx)
		b.redrawAll(ctx)
		return
	}
	if ev.Topic != agentsapi.TopicChanged && ev.Topic != agentsapi.TopicTurn {
		return
	}
	var p agentsapi.Changed
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		logError(ev.Topic, err)
		return
	}
	if p.Workspace == "" || ev.Topic == agentsapi.TopicChanged && slices.Contains(quietChanges, p.Kind) {
		return
	}
	b.live.invalidate(p.Workspace)
	switch {
	case ev.Topic != agentsapi.TopicChanged || p.Session == "":
	case p.Status == agentsapi.StatusClosed || p.Kind == agentsapi.ChangeDeleted:
		b.sessionStopped(ctx, p.Workspace, p.Session)
	case p.Kind == agentsapi.ChangeStatus:
		b.sessionStatus(ctx, p.Workspace, p.Session, p.Status)
	}
	if p.Session != "" {
		b.recoverStarts(ctx, p.Workspace, p.Session)
		b.followTalk(ctx, p.Workspace, p.Session)
	}
	b.redraw(ctx, p.Workspace)
}

func (b *backlog) catchUp(ctx context.Context) {
	all, err := b.h.ListWorkspaces(ctx)
	logError("list workspaces", err)
	for _, ws := range all {
		b.recoverStarts(ctx, ws.ID, "")
	}
	b.reconcileAllTalks(ctx)
}

func (b *backlog) changed(ctx context.Context, workspaceID string, id int, kind string) {
	b.publishChange(ctx, workspaceID, id, kind)
	b.render(ctx, workspaceID)
}

func (b *backlog) publishChange(ctx context.Context, workspaceID string, id int, kind string) {
	_, err := b.h.Publish(ctx, backlogapi.TopicChanged, changedEvent{Workspace: workspaceID, ID: id, Kind: kind})
	logError("publish "+backlogapi.TopicChanged, err)
}

func logError(what string, err error) {
	pluginsdk.LogError("backlog", what, err)
}
