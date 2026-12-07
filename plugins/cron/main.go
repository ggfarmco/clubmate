package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
)

const (
	jobPrefix = "job/"
	idPrefix  = "cj"
)

var uiCommands = map[string]string{
	"pause":     "cron.pause",
	"resume":    "cron.resume",
	"run":       "cron.run",
	"runMissed": "cron.run",
	"delete":    "cron.delete",
}

type app struct {
	mu            sync.Mutex
	jobs          map[string]*Job
	inFlight      map[string]bool
	drafts        map[string]draft
	sentReminders map[string][]reminder
	runs          sync.WaitGroup
	runRows       automation.Runs
	registry      *automation.Registry[*Job]
	store         automation.Storage[*Job]
	host          *pluginsdk.Host
	ready         chan struct{}
	poke          chan struct{}
	now           func() time.Time
	runCommand    func(ctx context.Context, req automation.CommandRequest) (json.RawMessage, error)
	sessions      func(ctx context.Context, workspace string) ([]agentSession, error)
	workspaces    func(ctx context.Context) ([]pluginsdk.Workspace, error)
	render        func(ctx context.Context, workspace string) error
}

func main() {
	a := newApp()
	pluginsdk.Main(pluginsdk.Plugin{Init: a.init, UIEvent: a.uiEvent, Command: a.command, BusEvent: a.busEvent})
}

func newApp() *app {
	a := &app{
		jobs:          map[string]*Job{},
		inFlight:      map[string]bool{},
		drafts:        map[string]draft{},
		sentReminders: map[string][]reminder{},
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
		Sessions:   func(ctx context.Context, ws string) ([]agentSession, error) { return a.sessions(ctx, ws) },
		Workspaces: func(ctx context.Context) ([]pluginsdk.Workspace, error) { return a.workspaces(ctx) },
		Commands:   func(ctx context.Context) (map[string]string, error) { return agentcall.CommandTitles(ctx, a.host) },
		Render: func(ctx context.Context, ws string) error {
			err := a.render(ctx, ws)
			a.feedReminders(ctx, ws)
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
	st := &automation.Store[Job, *Job]{Host: h, Prefix: jobPrefix, Noun: "job", Log: logError}
	jobs, err := st.Load(ctx)
	if err != nil {
		return err
	}
	a.store = st
	a.mu.Lock()
	for _, j := range jobs {
		a.jobs[j.ID] = j
		if to, ok := automation.RenameCommand(j.Command); ok {
			j.Command = to
			logError(st.Save(ctx, j))
		}
	}
	a.mu.Unlock()
	logError(automation.MoveSelections(ctx, h, sidebarSlot))
	h.Screen(listRoute, a.listScreen)
	h.Screen(jobRoute, a.jobScreen)
	h.On(listRoute, actDuplicate, a.duplicateAction)
	h.On(jobRoute, actDuplicate, a.duplicateAction)
	h.OnClose(jobRoute, a.jobClosed)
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
		a.forgetReminders()
	}
	a.registry.BusEvent(ctx, ev)
	if ev.Topic == automation.TopicWorkspaceDeleted {
		a.forgetWorkspaceReminders(ev.Payload)
	}
}

func (a *app) forgetWorkspaceReminders(payload json.RawMessage) {
	var p contract.WorkspaceDeleted
	if json.Unmarshal(payload, &p) != nil || len(a.reminders(p.Workspace)) > 0 {
		return
	}
	a.mu.Lock()
	delete(a.sentReminders, p.Workspace)
	a.mu.Unlock()
}

func (a *app) uiEvent(ctx context.Context, _ *pluginsdk.Host, ev pluginsdk.UIEvent) (any, error) {
	select {
	case <-a.ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	var id string
	switch ev.Route {
	case jobRoute:
		if ev.NodeID == kindsID {
			return nil, a.askFromRow(ctx, ev)
		}
		if ev.NodeID == automation.AskID {
			return nil, a.askAgent(ctx, ev.WorkspaceID, "")
		}
		if _, strip := automation.ActionTarget(ev.NodeID, stripNode); ev.NodeID == automation.HistoryID || strip {
			if ev.Action == actShowLog {
				return nil, a.showLog(ctx, ev)
			}
			if err := a.runRows.Handle(ctx, a.host, ev); err != nil {
				return nil, err
			}
			a.registry.Invalidate(ev.WorkspaceID)
			a.registry.Flush(ctx)
			return nil, nil
		}
		if owner, ok := agentpick.Target(ev.NodeID); ok && (ev.Action == agentpick.Action || ev.Action == agentpick.DraftAction) {
			return nil, a.pickAgent(ctx, ev, owner)
		}
		if ev.NodeID == doesFlowID {
			var card string
			_ = json.Unmarshal(ev.Value, &card)
			if ev.Action != actOpen || !strings.HasPrefix(card, "agt_") {
				return nil, nil
			}
			return nil, agentcall.Reveal(ctx, a.host, ev.WorkspaceID, card)
		}
		target, ok := automation.ActionTarget(ev.NodeID, ev.Action)
		if !ok {
			return nil, nil
		}
		if ev.Action == automation.ActReveal {
			return a.revealOwner(ctx, ev.WorkspaceID, target)
		}
		id = target
	case listRoute:
		if ev.Action == actSelect {
			return nil, a.closeEdit(ctx, ev.WorkspaceID)
		}
		if err := json.Unmarshal(ev.Value, &id); err != nil {
			return nil, fmt.Errorf("%s value: %w", ev.Action, err)
		}
	default:
		return nil, nil
	}
	if ev.Action == actSave {
		return nil, a.save(ctx, ev, id)
	}
	if automation.IsToggle(ev.Action) {
		if ev.Action == automation.ActEdit {
			a.mu.Lock()
			delete(a.drafts, ev.WorkspaceID)
			a.mu.Unlock()
		}
		if err := automation.Toggle(ctx, a.host, ev.Action, ev.WorkspaceID, id); err != nil {
			return nil, err
		}
		a.registry.Invalidate(ev.WorkspaceID)
		a.registry.Flush(ctx)
		return nil, nil
	}
	if ev.Action == actMissed {
		return nil, a.setMissed(ctx, ev, id)
	}
	cmdID, ok := uiCommands[ev.Action]
	if !ok {
		return nil, fmt.Errorf("%w: action %q", agentcall.ErrUnknownCommand, ev.Action)
	}
	args, err := json.Marshal(automation.IDArgs{ID: id})
	if err != nil {
		return nil, err
	}
	cmd := pluginsdk.CommandRun{ID: cmdID, WorkspaceID: ev.WorkspaceID, Args: args, Agent: ev.Agent, Caller: ev.Caller}
	if cmdID == "cron.run" {
		if _, err := a.registry.Authorized(ctx, cmd, id); err != nil {
			return nil, err
		}
		ctx = context.WithoutCancel(ctx)
		a.runs.Go(func() {
			_, err := a.command(ctx, nil, cmd)
			logError(err)
		})
		return nil, nil
	}
	_, err = a.command(ctx, nil, cmd)
	return nil, err
}

func (a *app) closeEdit(ctx context.Context, workspace string) error {
	closed, err := automation.Close(ctx, a.host, automation.ActEdit, workspace)
	if err != nil {
		return err
	}
	a.mu.Lock()
	delete(a.drafts, workspace)
	a.mu.Unlock()
	if closed {
		a.registry.Invalidate(workspace)
		a.registry.Flush(ctx)
	}
	return nil
}

func (a *app) showLog(ctx context.Context, ev pluginsdk.UIEvent) error {
	var job string
	if current := automation.HelpParam(a.registry.InWorkspace(ev.WorkspaceID), ev.Params[jobParam]); current != nil {
		job = current.ID
	}
	ev.Action = actSelect
	if err := a.runRows.Handle(ctx, a.host, ev); err != nil {
		return err
	}
	if err := automation.Show(ctx, a.host, automation.ActRunJSON, ev.WorkspaceID, job); err != nil {
		return err
	}
	a.registry.Invalidate(ev.WorkspaceID)
	a.registry.Flush(ctx)
	return nil
}

func (a *app) setMissed(ctx context.Context, ev pluginsdk.UIEvent, id string) error {
	var policy string
	if err := json.Unmarshal(ev.Value, &policy); err != nil {
		return fmt.Errorf("%s value: %w", ev.Action, err)
	}
	if policy != missedOnce && policy != missedSkip {
		return fmt.Errorf("%s value: unknown policy %q", ev.Action, policy)
	}
	args, err := json.Marshal(jobArgs{ID: id, Missed: policy})
	if err != nil {
		return err
	}
	_, err = a.command(ctx, nil, pluginsdk.CommandRun{ID: "cron.update", WorkspaceID: ev.WorkspaceID, Args: args, Agent: ev.Agent, Caller: ev.Caller})
	return err
}

func (a *app) revealOwner(ctx context.Context, workspace, id string) (any, error) {
	a.mu.Lock()
	var owner string
	if j, ok := a.jobs[id]; ok && j.Workspace == workspace {
		owner = j.Owner
	}
	a.mu.Unlock()
	if owner == "" {
		return nil, fmt.Errorf("job %q has no owner session", id)
	}
	if err := agentcall.Reveal(ctx, a.host, workspace, owner); err != nil {
		return nil, err
	}
	return agentcall.Open(owner, 0), nil
}

func (a *app) renderWorkspace(ctx context.Context, workspace string) error {
	a.publishActivities(ctx, workspace)
	return errors.Join(a.host.Invalidate(ctx, workspace, listRoute, nil), a.host.Invalidate(ctx, workspace, jobRoute, nil))
}

func (a *app) listScreen(_ context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	return listScreen(a.registry.InWorkspace(r.WorkspaceID), a.now()), nil
}

func (a *app) jobScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	workspace := r.WorkspaceID
	jobs := a.registry.InWorkspace(workspace)
	current := automation.HelpParam(jobs, r.Params[jobParam])
	var id string
	if current != nil {
		id = current.ID
	}
	open, err := automation.ReadOpen(ctx, a.host, workspace, id)
	if err != nil {
		return sdui.Screen{}, err
	}
	runs, err := a.runRows.View(ctx, a.host, workspace)
	if err != nil {
		return sdui.Screen{}, err
	}
	titles, statuses := a.registry.Names(ctx, workspace, jobs)
	a.mu.Lock()
	d := a.drafts[workspace]
	a.mu.Unlock()
	var cat agentpick.Catalog
	if current != nil && current.Command == agentNewCommand {
		cat = a.catalog(ctx, workspace)
	}
	return jobScreen(current, jobs, titles, statuses, open, runs, d, cat, a.now()), nil
}

func (a *app) jobClosed(ctx context.Context, r pluginsdk.ScreenRequest) {
	id := r.Params[jobParam]
	closed, err := automation.CloseFor(ctx, a.host, automation.ActEdit, r.WorkspaceID, id)
	if err != nil || !closed {
		logError(err)
		return
	}
	a.mu.Lock()
	if a.drafts[r.WorkspaceID].job == id {
		delete(a.drafts, r.WorkspaceID)
	}
	a.mu.Unlock()
	a.registry.Invalidate(r.WorkspaceID)
	a.registry.Flush(ctx)
}

func (a *app) duplicateAction(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	id, err := eventJob(ev)
	if err != nil {
		return sdui.Result{}, err
	}
	copied, err := a.duplicate(ctx, ev.WorkspaceID, id)
	if err != nil {
		return sdui.Result{}, err
	}
	to := &sdui.NavTarget{Route: jobRoute, Params: sdui.Params{jobParam: copied}}
	if ev.Route == jobRoute {
		return sdui.Result{Nav: &sdui.Nav{Replace: to}}, nil
	}
	return sdui.Result{Nav: &sdui.Nav{Push: to}}, nil
}

func eventJob(ev pluginsdk.UIEvent) (string, error) {
	if ev.Route == jobRoute {
		id, ok := automation.ActionTarget(ev.NodeID, ev.Action)
		if !ok {
			return "", fmt.Errorf("%s: node %q names no job", ev.Action, ev.NodeID)
		}
		return id, nil
	}
	var id string
	if err := json.Unmarshal(ev.Value, &id); err != nil {
		return "", fmt.Errorf("%s value: %w", ev.Action, err)
	}
	return id, nil
}

func (a *app) duplicate(ctx context.Context, workspace, jobID string) (string, error) {
	a.mu.Lock()
	j, ok := a.jobs[jobID]
	if !ok || j.Workspace != workspace {
		a.mu.Unlock()
		return "", fmt.Errorf("cron job %q not found", jobID)
	}
	c := j.Clone()
	c.Name += " copy"
	c.Enabled, c.Failures, c.LastError, c.History = false, 0, "", nil
	c.Paused = automation.Pause(nil, a.now(), "")
	for c.ID == j.ID || a.jobs[c.ID] != nil {
		c.ID = id.New(idPrefix)
	}
	err := a.put(ctx, c)
	a.mu.Unlock()
	if err != nil {
		return "", err
	}
	a.registry.Invalidate(workspace)
	a.registry.Flush(ctx)
	return c.ID, nil
}

func (a *app) callCommand(ctx context.Context, req automation.CommandRequest) (json.RawMessage, error) {
	return automation.CallCommand(ctx, a.host, req)
}

func (a *app) catalog(ctx context.Context, workspace string) agentpick.Catalog {
	var root string
	if wss, err := a.workspaces(ctx); err == nil {
		root = agentpick.Root(wss, workspace)
	}
	cat, err := agentpick.Fetch(ctx, func(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
		return a.runCommand(ctx, automation.CommandRequest{ID: agentpick.Command, WorkspaceID: workspace, Args: args})
	}, root)
	logError(err)
	return cat
}

func (a *app) listWorkspaces(ctx context.Context) ([]pluginsdk.Workspace, error) {
	return a.host.ListWorkspaces(ctx)
}

func (a *app) agentSessions(ctx context.Context, workspace string) ([]agentSession, error) {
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
