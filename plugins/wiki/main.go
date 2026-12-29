package main

import (
	"context"
	"encoding/json"
	"maps"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/backlogapi"
	"clubmate/plugins/internal/cardcall"
	"clubmate/plugins/internal/coalesce"
	"clubmate/plugins/internal/editorcall"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/wikiapi"
)

type wiki struct {
	h       *pluginsdk.Host
	people  *pluginsdk.People
	now     func() time.Time
	mu      sync.Mutex
	spaces  map[string]bool
	read    map[string]*readState
	sigs    map[string]string
	links   map[string]map[string]linkEntry
	editors *editorcall.Watcher

	versionsMu sync.Mutex
	versions   map[versionKey]pageVersion

	cards cardcall.Cards
	tasks coalesce.Lists[taskKey, linkedTask]
}

type changedEvent struct {
	Workspace string `json:"workspace"`
	Page      string `json:"page"`
}

func newWiki() *wiki {
	return &wiki{now: time.Now, spaces: map[string]bool{}, read: map[string]*readState{}, sigs: map[string]string{}, links: map[string]map[string]linkEntry{}, versions: map[versionKey]pageVersion{}, tasks: coalesce.Lists[taskKey, linkedTask]{Limit: keptTaskSets}}
}

func main() {
	w := newWiki()
	pluginsdk.Main(pluginsdk.Plugin{Init: w.init, Command: w.command, BusEvent: w.busEvent})
}

func (w *wiki) init(ctx context.Context, h *pluginsdk.Host) error {
	w.h, w.cards.Host = h, h
	w.editors = editorcall.New(h, func() { w.redrawAll(context.WithoutCancel(ctx), pageRoutes...) })
	w.people = h.NewPeople(func(ctx context.Context, workspace string) {
		w.redraw(ctx, workspace, routeList, routePage, routeHistory)
	})
	w.addScreens(h)
	ready, err := h.Publish(ctx, h.PluginID()+".ready", nil)
	if err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, contract.TopicWorkspaceDeleted, ready.Seq); err != nil {
		return err
	}
	for _, topic := range append([]string{contract.TopicPeopleChanged, contract.TopicUIOpened, contract.TopicUIIdle, backlogapi.TopicChanged, backlogapi.TopicReady}, factoryapi.RefTopics...) {
		if _, err := h.Subscribe(ctx, topic, ready.Seq); err != nil {
			return err
		}
	}
	if err := w.editors.Start(ctx, h, ready.Seq); err != nil {
		return err
	}
	present, err := h.Presence(ctx)
	if err != nil {
		return err
	}
	for _, id := range present {
		w.present(ctx, id, true)
	}
	go w.poll(h.Own("look for changed wiki pages"))
	return nil
}

func (w *wiki) busEvent(ctx context.Context, _ *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	if ev.Topic == contract.TopicPeopleChanged {
		logError(ev.Topic, w.people.Changed(ev))
		return
	}
	w.editors.Handle(ev.Topic, ev.Payload)
	if strings.HasPrefix(ev.Topic, "ui.") {
		var ui contract.UIPresence
		if err := json.Unmarshal(ev.Payload, &ui); err != nil {
			logError(ev.Topic, err)
			return
		}
		w.present(ctx, ui.Workspace, ev.Topic == contract.TopicUIOpened)
		return
	}
	if w.tasksEvent(ctx, ev) {
		return
	}
	if ev.Topic != contract.TopicWorkspaceDeleted {
		w.cardsEvent(ctx, ev)
		return
	}
	var p contract.WorkspaceDeleted
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		logError(ev.Topic, err)
		return
	}
	w.cards.Forget(p.Workspace)
	w.tasks.Forget(func(key taskKey) bool { return key.workspace == p.Workspace })
	w.mu.Lock()
	delete(w.spaces, p.Workspace)
	delete(w.read, p.Workspace)
	w.mu.Unlock()
	logError("forget read state "+p.Workspace, w.h.StorageDelete(ctx, readKey(p.Workspace)))
}

func (w *wiki) present(ctx context.Context, workspaceID string, on bool) {
	w.mu.Lock()
	w.spaces[workspaceID] = on
	w.mu.Unlock()
	if on {
		logError("activities "+workspaceID, w.refreshActivities(ctx, workspaceID))
	}
}

func (w *wiki) changed(ctx context.Context, workspaceID string, pages ...string) {
	for _, page := range pages {
		_, err := w.h.Publish(ctx, wikiapi.TopicChanged, changedEvent{Workspace: workspaceID, Page: page})
		logError("publish "+wikiapi.TopicChanged, err)
	}
	w.mu.Lock()
	spaces := maps.Clone(w.spaces)
	w.mu.Unlock()
	spaces[workspaceID] = true
	for id, on := range spaces {
		w.redraw(ctx, id, allRoutes...)
		if on {
			logError("activities "+id, w.refreshActivities(ctx, id))
		}
	}
}

func logError(what string, err error) {
	pluginsdk.LogError("wiki", what, err)
}
