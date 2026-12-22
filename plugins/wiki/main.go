package main

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/slots"
	"clubmate/plugins/internal/wikiapi"
)

const (
	changedTopic = "wiki.changed"
)

type wiki struct {
	h       *pluginsdk.Host
	now     func() time.Time
	mu      sync.Mutex
	ui      map[string]*workspaceUI
	painter *slots.Painter
	sigs    map[string]string
	links   map[string]map[string]linkEntry

	versionsMu sync.Mutex
	versions   map[versionKey]pageVersion
}

type changedEvent struct {
	Workspace string `json:"workspace"`
	Page      string `json:"page"`
}

func newWiki() *wiki {
	return &wiki{now: time.Now, ui: map[string]*workspaceUI{}, painter: slots.NewPainter(viewPrefix, pagesOf), sigs: map[string]string{}, links: map[string]map[string]linkEntry{}, versions: map[versionKey]pageVersion{}}
}

func main() {
	w := newWiki()
	pluginsdk.Main(pluginsdk.Plugin{Init: w.init, Command: w.command, UIEvent: w.uiEvent, BusEvent: w.busEvent})
}

func (w *wiki) init(ctx context.Context, h *pluginsdk.Host) error {
	w.h = h
	ready, err := h.Publish(ctx, h.PluginID()+".ready", nil)
	if err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, contract.TopicWorkspaceDeleted, ready.Seq); err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, "ui.*", ready.Seq); err != nil {
		return err
	}
	go w.poll(context.Background())
	return w.loadPresence(ctx)
}

func (w *wiki) busEvent(ctx context.Context, _ *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	if strings.HasPrefix(ev.Topic, "ui.") {
		w.presenceEvent(ctx, ev)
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
	w.painter.Forget(p.Workspace)
	w.mu.Lock()
	delete(w.ui, p.Workspace)
	w.mu.Unlock()
	logError("forget read state "+p.Workspace, w.h.StorageDelete(ctx, readKey(p.Workspace)))
}

func (w *wiki) changed(ctx context.Context, workspaceID, page string) {
	_, err := w.h.Publish(ctx, changedTopic, changedEvent{Workspace: workspaceID, Page: page})
	logError("publish "+changedTopic, err)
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
