package main

import (
	"context"
	"encoding/json"
	"sync"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorroot"
	"clubmate/plugins/internal/tuihost"
)

const (
	closedTopic     = "editor-nvim.closed"
	sessionTitle    = "nvim"
	gitChangedTopic = "git.changed"
)

type app struct {
	host     *tuihost.Host[*client, nvimState]
	offerMu  sync.Mutex
	themeMu  sync.Mutex
	heads    *editorroot.Heads
	branchMu sync.Mutex

	activities coalescer
	needsMu    sync.Mutex
	needs      map[string]map[string]bool
	rows       map[string]listRows

	fronts frontReviews
}

func main() {
	a := &app{}
	a.host = tuihost.New(a.spec())
	a.heads = editorroot.NewHeads(a.host.IsDeleted)
	pluginsdk.Main(pluginsdk.Plugin{Init: a.init, Command: a.command, BusEvent: a.busEvent, FSChanged: a.fsChanged})
}

func (a *app) init(ctx context.Context, h *pluginsdk.Host) error {
	a.addRoutes(h)
	ready, err := h.Publish(ctx, h.PluginID()+".ready", nil)
	if err != nil {
		return err
	}
	var themeSeq int64
	if _, err := h.StorageGet(ctx, themeSeqKey, &themeSeq); err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, themeTopic, themeSeq); err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, contract.TopicWorkspaceCreated+","+contract.TopicActivities+","+gitChangedTopic, ready.Seq); err != nil {
		return err
	}
	if err := a.host.Init(ctx, h, ready.Seq); err != nil {
		return err
	}
	go a.publishAllActivities(context.WithoutCancel(ctx), h)
	if _, err := h.Subscribe(ctx, editorapi.TopicCurrentReview, 0); err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, editorapi.TopicReady, ready.Seq); err != nil {
		return err
	}
	go a.handReviews(ctx, h)
	return nil
}

func (a *app) busEvent(ctx context.Context, h *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	if ev.Topic == contract.TopicWorkspaceCreated || ev.Topic == contract.TopicWorkspaceUpdated || ev.Topic == gitChangedTopic {
		var p contract.WorkspaceDeleted
		if err := json.Unmarshal(ev.Payload, &p); err == nil && p.Workspace != "" {
			go a.publishActivities(ctx, h, p.Workspace)
		}
	}
	if ev.Topic == contract.TopicActivities {
		var p contract.Activities
		if err := json.Unmarshal(ev.Payload, &p); err == nil && ev.Source == "plugin:"+agentsPlugin && p.Plugin == agentsPlugin && a.keepWaiting(p) {
			go a.publishActivities(ctx, h, p.Workspace)
		}
		return
	}
	if ev.Topic == gitChangedTopic {
		return
	}
	if ev.Topic == contract.TopicUIScreen {
		var screen contract.UIScreen
		if err := json.Unmarshal(ev.Payload, &screen); err == nil {
			go a.screenShown(h, screen)
		}
	}
	if a.host.BusEvent(ctx, h, ev) {
		if ev.Topic == contract.TopicWorkspaceDeleted {
			var p contract.WorkspaceDeleted
			if err := json.Unmarshal(ev.Payload, &p); err == nil {
				a.unwatch(ctx, h, p.Workspace)
				a.forgetWaiting(p.Workspace)
			}
		}
		return
	}
	switch ev.Topic {
	case editorapi.TopicReady:
		go a.handReviews(ctx, h)
	case editorapi.TopicCurrentReview:
		a.reviewInFront(h, ev.Payload)
	case themeTopic:
		a.themeChanged(ev.Payload)
		if err := h.StorageSet(ctx, themeSeqKey, ev.Seq); err != nil {
			logError(themeTopic, err)
		}
	}
}

func logError(what string, err error) {
	pluginsdk.LogError("editor-nvim", what, err)
}
