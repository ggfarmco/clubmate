package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
)

type app struct {
	mu         sync.Mutex
	triggers   map[string]*Trigger
	inFlight   map[string]int
	held       map[string]heldEvent
	fired      map[string][]time.Time
	shapes     map[string]*graphShape
	runs       sync.WaitGroup
	lastSeq    atomic.Int64
	registry   *automation.Registry[*Trigger]
	store      automation.Storage[*Trigger]
	host       *pluginsdk.Host
	ready      chan struct{}
	now        func() time.Time
	runCommand func(ctx context.Context, req automation.CommandRequest) (json.RawMessage, error)
	sessions   func(ctx context.Context, workspace string) ([]agentsapi.Session, error)
	workspaces func(ctx context.Context) ([]pluginsdk.Workspace, error)
	render     func(ctx context.Context, workspace string) error
	notify     func(ctx context.Context, t *Trigger)
	cronName   func(ctx context.Context, workspace, id string) string
}

func main() {
	a := newApp()
	pluginsdk.Main(pluginsdk.Plugin{Init: a.init, Command: a.command, BusEvent: a.busEvent, BusClosed: a.busClosed})
}

func newApp() *app {
	a := &app{
		triggers: map[string]*Trigger{},
		inFlight: map[string]int{},
		held:     map[string]heldEvent{},
		fired:    map[string][]time.Time{},
		shapes:   map[string]*graphShape{},
		ready:    make(chan struct{}),
		now:      time.Now,
	}
	a.runCommand = a.callCommand
	a.sessions = a.agentSessions
	a.workspaces = a.listWorkspaces
	a.render = a.renderWorkspace
	a.notify = a.notifyPaused
	a.cronName = a.cronJobName
	a.registry = &automation.Registry[*Trigger]{
		Mu:             &a.mu,
		Items:          a.triggers,
		Noun:           "trigger",
		Address:        func(id string) string { return triggerActivityID(sectionID, id) },
		Sessions:       func(ctx context.Context, ws string) ([]agentsapi.Session, error) { return a.sessions(ctx, ws) },
		Workspaces:     func(ctx context.Context) ([]pluginsdk.Workspace, error) { return a.workspaces(ctx) },
		Commands:       func(ctx context.Context) (map[string]string, error) { return agentcall.CommandTitles(ctx, a.host) },
		Render:         func(ctx context.Context, ws string) error { return a.render(ctx, ws) },
		Save:           func(ctx context.Context, t *Trigger) error { return a.store.Save(ctx, t) },
		Drop:           a.drop,
		SessionDeleted: a.unhold,
		Notify:         automation.HostNotify(func() *pluginsdk.Host { return a.host }),
		Log:            logError,
	}
	return a
}

func (a *app) init(ctx context.Context, h *pluginsdk.Host) error {
	a.host = h
	a.addRoutes(h)
	st := &automation.Store[Trigger, *Trigger]{Host: h, Prefix: triggerPrefix, Noun: "trigger", Log: logError}
	triggers, err := st.Load(ctx)
	if err != nil {
		return err
	}
	a.store = st
	a.mu.Lock()
	for _, t := range triggers {
		if t.Run == "" {
			t.Args = agentpick.OldRecord(t.Command, t.Owner, t.Args)
		}
		a.triggers[t.ID] = t
	}
	a.mu.Unlock()
	logError(automation.ClearViewKeys(ctx, h))
	ready, err := h.Publish(ctx, h.PluginID()+".ready", nil)
	if err != nil {
		return err
	}
	a.lastSeq.Store(ready.Seq)
	if _, err := h.Subscribe(ctx, anyTopic, ready.Seq); err != nil {
		return err
	}
	close(a.ready)
	a.registry.Prune(ctx)
	a.registry.ReconcileAll(ctx)
	a.registry.RenderAll(ctx)
	return nil
}

func (a *app) busEvent(ctx context.Context, _ *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	select {
	case <-a.ready:
	case <-ctx.Done():
		return
	}
	a.lastSeq.Store(ev.Seq)
	if !fromOwner(ev) {
		logError(fmt.Errorf("ignore %s from %s: only its owner fires triggers", ev.Topic, ev.Source))
		return
	}
	a.dispatch(ctx, ev)
	a.registry.BusEvent(ctx, ev)
}

func (a *app) busClosed(ctx context.Context, h *pluginsdk.Host, _ string, cause error) {
	logError(fmt.Errorf("bus subscription closed: %w", cause))
	if _, err := h.Subscribe(ctx, anyTopic, a.lastSeq.Load()); err != nil {
		logError(fmt.Errorf("resubscribe: %w", err))
	}
}

func (a *app) renderWorkspace(ctx context.Context, workspace string) error {
	a.publishActivities(ctx, workspace, a.registry.InWorkspace(workspace))
	var errs []error
	for _, route := range routes {
		errs = append(errs, a.host.Invalidate(ctx, workspace, route, nil))
	}
	return errors.Join(errs...)
}

func (a *app) catalog(ctx context.Context, workspace, owner string) agentpick.Catalog {
	cat, err := a.loadCatalog(ctx, workspace, owner)
	logError(err)
	return cat
}

func (a *app) loadCatalog(ctx context.Context, workspace, owner string) (agentpick.Catalog, error) {
	return agentpick.Load(ctx, workspace, owner, a.workspaces, a.sessions, a.runCommand)
}

func (a *app) runNow(ctx context.Context, workspace, id string) error {
	a.mu.Lock()
	t, err := a.registry.Lookup(workspace, id)
	if err != nil {
		a.mu.Unlock()
		return err
	}
	t = t.Clone()
	if a.running(t) {
		a.mu.Unlock()
		return fmt.Errorf("trigger %q is already running", t.Name)
	}
	a.inFlight[id]++
	a.mu.Unlock()
	a.runs.Go(func() { logError(a.settle(ctx, id, a.fire(ctx, t, pluginsdk.Event{Topic: manualTopic}), false)) })
	return nil
}

func (a *app) callCommand(ctx context.Context, req automation.CommandRequest) (json.RawMessage, error) {
	return automation.CallCommand(ctx, a.host, req)
}

func (a *app) listWorkspaces(ctx context.Context) ([]pluginsdk.Workspace, error) {
	return a.host.ListWorkspaces(ctx)
}

func (a *app) agentSessions(ctx context.Context, workspace string) ([]agentsapi.Session, error) {
	return agentcall.Sessions(ctx, a.host, workspace)
}
