package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorroot"
	"clubmate/plugins/internal/tuihost"
)

const (
	mainSlot           = "editor-nvim.main"
	statusSlot         = "editor-nvim.status"
	reviewSlot         = "editor-nvim.review"
	currentReviewTopic = "editor-nvim.review.current"
	closedTopic        = "editor-nvim.closed"
	sessionTitle       = "nvim"
	gitChangedTopic    = "git.changed"
)

var errUnknownAction = errors.New("unknown action")

type app struct {
	host     *tuihost.Host[*client, nvimState]
	offerMu  sync.Mutex
	themeMu  sync.Mutex
	heads    *editorroot.Heads
	branchMu sync.Mutex

	activities coalescer
	needsMu    sync.Mutex
	needs      map[string]map[string]bool

	reviewMu         sync.Mutex
	reviews          map[string]*review
	reviewSel        map[string]string
	reviewLayouts    map[string]string
	reviewPublished  map[string]editorapi.Review
	tabMu            sync.Mutex
	reviewTabs       map[string]editorTab
	currentSent      map[string]editorapi.CurrentReview
	reviewSeq        int
	reviewWatched    map[*client]bool
	reviewStatusHint func(workspaceID string)
	reviewDBMu       sync.Mutex
	reviewDBPending  map[string]bool
	reviewDBDelay    time.Duration
	held             map[string]heldComments
	sendTurns        map[string]chan struct{}
	sentAt           map[string]time.Time
	nrev             string
	readComments     commentReader
	sheetSeq         int64
}

func main() {
	a := &app{
		reviews:         map[string]*review{},
		reviewSel:       map[string]string{},
		reviewLayouts:   map[string]string{},
		reviewPublished: map[string]editorapi.Review{},
		reviewTabs:      map[string]editorTab{},
		currentSent:     map[string]editorapi.CurrentReview{},
		reviewWatched:   map[*client]bool{},
		reviewDBDelay:   reviewDBDelay,
		held:            map[string]heldComments{},
		sendTurns:       map[string]chan struct{}{},
		sentAt:          map[string]time.Time{},
	}
	a.host = tuihost.New(a.spec())
	a.heads = editorroot.NewHeads(a.host.IsDeleted)
	pluginsdk.Main(pluginsdk.Plugin{Init: a.init, UIEvent: a.uiEvent, Command: a.command, BusEvent: a.busEvent, FSChanged: a.fsChanged})
}

func (a *app) init(ctx context.Context, h *pluginsdk.Host) error {
	a.reviewStatusHint = func(workspaceID string) { a.refreshStatus(h, workspaceID) }
	a.nrev = filepath.Join(pluginsdk.ResourcesDir(), "tools", "nrev")
	a.readComments = nrevComments(a.nrev)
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
	go a.pruneReviews(ctx, h, time.Now())
	go a.pruneSends(ctx, h, time.Now())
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
	case themeTopic:
		a.themeChanged(ev.Payload)
		if err := h.StorageSet(ctx, themeSeqKey, ev.Seq); err != nil {
			logError(themeTopic, err)
		}
	}
}

func (a *app) uiEvent(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) (any, error) {
	if ev.Slot == sidebarSlot {
		return nil, a.sidebarEvent(ctx, h, ev)
	}
	if ev.Slot == reviewSlot {
		return nil, a.reviewUIEvent(ctx, h, ev)
	}
	if ev.Slot == statusSlot && ev.Action == sendAction {
		return nil, a.sendFromStatus(ctx, h, ev.WorkspaceID)
	}
	if ok, err := a.host.UIEvent(ctx, h, ev); ok {
		return nil, err
	}
	return nil, fmt.Errorf("%w: %q", errUnknownAction, ev.Action)
}

func logError(what string, err error) {
	pluginsdk.LogError("editor-nvim", what, err)
}
