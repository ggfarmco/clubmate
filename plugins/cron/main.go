package main

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
)

const (
	jobPrefix = "job/"
	idPrefix  = "cj"
)

type app struct {
	mu            sync.Mutex
	jobs          map[string]*Job
	inFlight      map[string]bool
	sentReminders map[string]remindersArgs
	sentNews      map[string][]agentsapi.NewsEntry
	runs          sync.WaitGroup
	registry      *automation.Registry[*Job]
	store         automation.Storage[*Job]
	host          *pluginsdk.Host
	ready         chan struct{}
	poke          chan struct{}
	now           func() time.Time
	runCommand    func(ctx context.Context, req automation.CommandRequest) (json.RawMessage, error)
	sessions      func(ctx context.Context, workspace string) ([]agentsapi.Session, error)
	workspaces    func(ctx context.Context) ([]pluginsdk.Workspace, error)
	render        func(ctx context.Context, workspace string) error
}

func main() {
	a := newApp()
	pluginsdk.Main(pluginsdk.Plugin{Init: a.init, Command: a.command, BusEvent: a.busEvent})
}

func newApp() *app {
	a := &app{
		jobs:          map[string]*Job{},
		inFlight:      map[string]bool{},
		sentReminders: map[string]remindersArgs{},
		sentNews:      map[string][]agentsapi.NewsEntry{},
		ready:         make(chan struct{}),
		poke:          make(chan struct{}, 1),
		now:           wallNow,
	}
	a.runCommand = a.callCommand
	a.sessions = a.agentSessions
	a.workspaces = a.listWorkspaces
	a.render = a.renderWorkspace
	a.registry = &automation.Registry[*Job]{
		Mu:         &a.mu,
		Items:      a.jobs,
		Noun:       "job",
		Address:    func(id string) string { return jobActivityID(sectionID, id) },
		Sessions:   func(ctx context.Context, ws string) ([]agentsapi.Session, error) { return a.sessions(ctx, ws) },
		Workspaces: func(ctx context.Context) ([]pluginsdk.Workspace, error) { return a.workspaces(ctx) },
		Commands:   func(ctx context.Context) (map[string]string, error) { return agentcall.CommandTitles(ctx, a.host) },
		Render: func(ctx context.Context, ws string) error {
			err := a.render(ctx, ws)
			a.feedReminders(ctx, ws)
			a.feedNews(ctx, ws)
			return err
		},
		Save:    func(ctx context.Context, j *Job) error { return a.store.Save(ctx, j) },
		Drop:    a.drop,
		Changed: a.wake,
		Notify:  automation.HostNotify(func() *pluginsdk.Host { return a.host }),
		Log:     logError,
	}
	return a
}

func (a *app) init(ctx context.Context, h *pluginsdk.Host) error {
	a.host = h
	a.addRoutes(h)
	st := &automation.Store[Job, *Job]{Host: h, Prefix: jobPrefix, Noun: "job", Log: logError}
	jobs, err := st.Load(ctx)
	if err != nil {
		return err
	}
	a.store = st
	a.mu.Lock()
	for _, j := range jobs {
		j.Args = agentpick.OldRecord(j.Command, j.Owner, j.Args)
		a.jobs[j.ID] = j
	}
	a.mu.Unlock()
	logError(automation.ClearViewKeys(ctx, h))
	ready, err := h.Publish(ctx, h.PluginID()+".ready", nil)
	if err != nil {
		return err
	}
	topics := []string{agentsapi.TopicChanged, agentsapi.TopicReady, automation.TopicWorkspaceCreated, automation.TopicWorkspaceDeleted}
	for _, topic := range topics {
		if _, err := h.Subscribe(ctx, topic, ready.Seq); err != nil {
			return err
		}
	}
	close(a.ready)
	a.registry.Prune(ctx)
	go a.loop(ctx)
	a.registry.ReconcileAll(ctx)
	a.registry.RenderAll(ctx)
	return nil
}

func (a *app) loop(ctx context.Context) {
	timer := time.NewTimer(a.tick(ctx))
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-a.poke:
		}
		timer.Reset(a.tick(ctx))
		a.registry.Flush(ctx)
	}
}

func (a *app) busEvent(ctx context.Context, _ *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	select {
	case <-a.ready:
	case <-ctx.Done():
		return
	}
	if ev.Topic == agentsapi.TopicReady {
		a.forgetSent()
	}
	a.registry.BusEvent(ctx, ev)
	if ev.Topic == automation.TopicWorkspaceDeleted {
		a.forgetWorkspaceReminders(ev.Payload)
	}
}

func (a *app) forgetWorkspaceReminders(payload json.RawMessage) {
	var p contract.WorkspaceDeleted
	if json.Unmarshal(payload, &p) != nil || !a.reminders(p.Workspace).empty() {
		return
	}
	a.mu.Lock()
	delete(a.sentReminders, p.Workspace)
	delete(a.sentNews, p.Workspace)
	a.mu.Unlock()
}

func (a *app) renderWorkspace(ctx context.Context, workspace string) error {
	a.publishActivities(ctx, workspace)
	var errs []error
	for _, route := range routes {
		errs = append(errs, a.host.Invalidate(ctx, workspace, route, nil))
	}
	return errors.Join(errs...)
}

func (a *app) callCommand(ctx context.Context, req automation.CommandRequest) (json.RawMessage, error) {
	return automation.CallCommand(ctx, a.host, req)
}

func (a *app) catalog(ctx context.Context, workspace, owner string) agentpick.Catalog {
	cat, err := a.loadCatalog(ctx, workspace, owner)
	logError(err)
	return cat
}

func (a *app) loadCatalog(ctx context.Context, workspace, owner string) (agentpick.Catalog, error) {
	return agentpick.Load(ctx, workspace, owner, a.workspaces, a.sessions, a.runCommand)
}

func (a *app) listWorkspaces(ctx context.Context) ([]pluginsdk.Workspace, error) {
	return a.host.ListWorkspaces(ctx)
}

func (a *app) agentSessions(ctx context.Context, workspace string) ([]agentsapi.Session, error) {
	return agentcall.Sessions(ctx, a.host, workspace)
}

func (a *app) wake() {
	select {
	case a.poke <- struct{}{}:
	default:
	}
}

func wallNow() time.Time {
	return time.Now().Round(0)
}
