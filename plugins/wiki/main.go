package main

import (
	"context"
	"encoding/json"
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
	"clubmate/plugins/internal/slots"
	"clubmate/plugins/internal/wikiapi"
)

type wiki struct {
	h       *pluginsdk.Host
	now     func() time.Time
	mu      sync.Mutex
	ui      map[string]*workspaceUI
	painter *slots.Painter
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
	return &wiki{now: time.Now, ui: map[string]*workspaceUI{}, painter: slots.NewPainter(viewPrefix, pagesOf), sigs: map[string]string{}, links: map[string]map[string]linkEntry{}, versions: map[versionKey]pageVersion{}, tasks: coalesce.Lists[taskKey, linkedTask]{Limit: keptTaskSets}}
}

func main() {
	w := newWiki()
	pluginsdk.Main(pluginsdk.Plugin{Init: w.init, Command: w.command, UIEvent: w.uiEvent, BusEvent: w.busEvent})
}

func (w *wiki) init(ctx context.Context, h *pluginsdk.Host) error {
	w.h, w.cards.Host = h, h
	ready, err := h.Publish(ctx, h.PluginID()+".ready", nil)
	if err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, contract.TopicWorkspaceDeleted, ready.Seq); err != nil {
		return err
	}
	for _, topic := range append([]string{"ui.*", backlogapi.TopicChanged, backlogapi.TopicReady}, factoryapi.RefTopics...) {
		if _, err := h.Subscribe(ctx, topic, ready.Seq); err != nil {
			return err
		}
	}
	w.editors = editorcall.New(h, func() { w.renderAll(context.WithoutCancel(ctx)) })
	if err := w.editors.Start(ctx, h, ready.Seq); err != nil {
		return err
	}
	go w.poll(context.Background())
	return w.loadPresence(ctx)
}

func (w *wiki) busEvent(ctx context.Context, _ *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	w.editors.Handle(ev.Topic, ev.Payload)
	if strings.HasPrefix(ev.Topic, "ui.") {
		w.presenceEvent(ctx, ev)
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
	w.painter.Forget(p.Workspace)
	w.cards.Forget(p.Workspace)
	w.tasks.Forget(func(key taskKey) bool { return key.workspace == p.Workspace })
	w.mu.Lock()
	delete(w.ui, p.Workspace)
	w.mu.Unlock()
	logError("forget read state "+p.Workspace, w.h.StorageDelete(ctx, readKey(p.Workspace)))
}

func (w *wiki) changed(ctx context.Context, workspaceID, page string) {
	_, err := w.h.Publish(ctx, wikiapi.TopicChanged, changedEvent{Workspace: workspaceID, Page: page})
	logError("publish "+wikiapi.TopicChanged, err)
	if !w.painter.Present(workspaceID) {
		logError("activities "+workspaceID, w.refreshActivities(ctx, workspaceID))
	}
}

func (w *wiki) pageShown(ctx context.Context, u *workspaceUI, ev wikiapi.Page) {
	if u.shown == ev {
		return
	}
	if _, err := w.h.Publish(ctx, wikiapi.TopicPage, ev); err != nil {
		logError("publish "+wikiapi.TopicPage, err)
		return
	}
	u.shown = ev
}

func logError(what string, err error) {
	pluginsdk.LogError("wiki", what, err)
}
