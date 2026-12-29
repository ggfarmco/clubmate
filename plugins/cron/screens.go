package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/automation"
)

const (
	routeList = "cron.list"
	routeJob  = automation.RouteJob
	routeRun  = "cron.run"
	routeEdit = "cron.edit"

	runCommand    = "cron.run"
	updateCommand = "cron.update"
)

var routes = []string{routeList, routeJob, routeRun, routeEdit}

func (a *app) addRoutes(h *pluginsdk.Host) {
	screens := automation.Screens{Host: h, Ready: a.ready, Flush: a.registry.Flush}
	for route, draw := range map[string]pluginsdk.ScreenFunc{routeList: a.listScreen, routeJob: a.jobScreen, routeRun: a.runScreen, routeEdit: a.editScreen} {
		screens.Route(route, draw)
	}
	on := screens.On
	for _, route := range []string{routeList, routeJob} {
		on(route, automation.ActRun, a.runAction)
		on(route, automation.ActPause, automation.CommandAction(cmdid.CronPause, a.command))
		on(route, automation.ActResume, automation.CommandAction(cmdid.CronResume, a.command))
		on(route, automation.ActDelete, a.deleteAction)
		on(route, actDuplicate, a.duplicateAction)
	}
	on(routeList, automation.ActEdit, a.editAction)
	on(routeJob, actRunMissed, a.runAction)
	on(routeJob, actMissed, a.missedAction)
	on(routeJob, agentpick.Action, a.agentAction)
	on(routeJob, automation.ActReveal, a.revealOwner)
	on(routeJob, automation.ActOpen, a.openSession)
	on(routeJob, automation.ActShowRun, a.showRun)
	on(routeJob, actShowLog, a.showRun)
	on(routeJob, automation.ActAsk, automation.AskAction(a.askAgent))
	on(routeRun, automation.ActOpen, a.openRunSession)
	on(routeEdit, actSave, a.saveAction)
}

func (a *app) listScreen(_ context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	return listScreen(a.registry.InWorkspace(r.WorkspaceID), a.now()), nil
}

func (a *app) jobScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	jobs := a.registry.InWorkspace(r.WorkspaceID)
	if r.Params[automation.ParamID] == automation.HelpID {
		return sdui.Screen{Tree: helpView(jobs), Meta: sdui.ScreenMeta{Title: helpTitle}}, nil
	}
	j, err := a.registry.Get(r.WorkspaceID, r.Params[automation.ParamID])
	if err != nil {
		return sdui.Screen{}, err
	}
	titles, statuses := a.registry.Names(ctx, r.WorkspaceID, jobs)
	return jobScreen(j, titles, statuses, a.catalogOf(ctx, j), a.now()), nil
}

func (a *app) runScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	j, err := a.registry.Get(r.WorkspaceID, r.Params[automation.ParamID])
	if err != nil {
		return sdui.Screen{}, err
	}
	run, err := automation.FindRun(j.History, r.Params[automation.ParamRun])
	if err != nil {
		return sdui.Screen{}, err
	}
	titles, _ := a.registry.Names(ctx, r.WorkspaceID, []*Job{j})
	var actions []sdui.Node
	if titles[automation.RunSession(j.Command, run)] != "" {
		actions = append(actions, automation.ActionNode(j.ID, automation.DetailAction{Action: automation.ActOpen, Label: "Open session", Icon: "sparkles", Variant: sdui.VariantGhost}))
	}
	return sdui.Screen{Tree: automation.RunPage(j.Action(), headerIcon(j), run, jobLocation(j), titles, nil, actions...), Meta: sdui.ScreenMeta{Title: j.Name + " / Run"}}, nil
}

func (a *app) editScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	j, err := a.registry.Get(r.WorkspaceID, r.Params[automation.ParamID])
	if err != nil {
		return sdui.Screen{}, err
	}
	return sdui.Screen{Tree: editView(j, a.catalogOf(ctx, j)), Meta: sdui.ScreenMeta{Title: "Edit " + j.Name}}, nil
}

func (a *app) catalogOf(ctx context.Context, j *Job) agentpick.Catalog {
	if j.Command != agentNewCommand {
		return agentpick.Catalog{}
	}
	return a.catalog(ctx, j.Workspace, j.Owner)
}

func (a *app) deleteAction(ctx context.Context, ev pluginsdk.UIEvent, id string) (sdui.Result, error) {
	res, err := automation.CommandAction(cmdid.CronDelete, a.command)(ctx, ev, id)
	if err == nil && ev.Route == routeJob {
		res.Nav = &sdui.Nav{Pop: true}
	}
	return res, err
}

func (a *app) runAction(ctx context.Context, ev pluginsdk.UIEvent, id string) (sdui.Result, error) {
	cmd, err := automation.EventCommand(ev, runCommand, automation.IDArgs{ID: id})
	if err != nil {
		return sdui.Result{}, err
	}
	if _, err := a.registry.Authorized(ctx, cmd, id); err != nil {
		return sdui.Result{}, err
	}
	ctx = context.WithoutCancel(ctx)
	a.runs.Go(func() {
		_, err := a.command(ctx, nil, cmd)
		logError(err)
	})
	return sdui.Result{}, nil
}

func (a *app) missedAction(ctx context.Context, ev pluginsdk.UIEvent, id string) (sdui.Result, error) {
	policy, err := automation.EventText(ev)
	if err != nil {
		return sdui.Result{}, err
	}
	if policy != missedOnce && policy != missedSkip {
		return sdui.Result{}, fmt.Errorf("invalid_params: %s value: unknown policy %q", ev.Action, policy)
	}
	cmd, err := automation.EventCommand(ev, updateCommand, jobArgs{ID: id, Missed: policy})
	if err != nil {
		return sdui.Result{}, err
	}
	_, err = a.command(ctx, nil, cmd)
	return sdui.Result{}, err
}

func (a *app) agentAction(ctx context.Context, ev pluginsdk.UIEvent, id string) (sdui.Result, error) {
	pick, err := agentpick.PickedSeen(ev.Value)
	if err != nil {
		return sdui.Result{}, err
	}
	return a.changeJob(ctx, ev, id, pickFields, func(j *Job) (jobArgs, error) {
		if j.Command != agentNewCommand {
			return jobArgs{}, fmt.Errorf("the job %q starts no agent", j.Name)
		}
		fields := argFields(j)
		pick.Apply(fields)
		raw, err := json.Marshal(fields)
		return jobArgs{ID: id, Args: string(raw)}, err
	})
}

func (a *app) changeJob(ctx context.Context, ev pluginsdk.UIEvent, id string, fields func(*Job) []any, args func(*Job) (jobArgs, error)) (sdui.Result, error) {
	cmd, err := automation.EventCommand(ev, updateCommand, automation.IDArgs{ID: id})
	if err != nil {
		return sdui.Result{}, err
	}
	j, err := a.registry.Mutate(ctx, cmd, id, automation.Guard[*Job]{Seen: ev.Seen, Fields: fields}, func(j *Job) error {
		change, err := args(j)
		if err != nil {
			return err
		}
		return a.apply(ctx, j, change)
	})
	if err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{Value: map[string]string{"seen": automation.SeenOf(j, fields)}}, nil
}

func pickFields(j *Job) []any {
	return agentpick.SeenFields(j.Command, j.Args)
}

func (a *app) saveAction(ctx context.Context, ev pluginsdk.UIEvent, id string) (sdui.Result, error) {
	var values map[string]string
	if err := json.Unmarshal(ev.Value, &values); err != nil {
		return sdui.Result{}, fmt.Errorf("invalid_params: %s value: %w", ev.Action, err)
	}
	res, err := a.changeJob(ctx, ev, id, editFields, func(j *Job) (jobArgs, error) { return editArgs(j, values) })
	switch {
	case err == nil:
		res.Nav = &sdui.Nav{Pop: true}
	case pluginsdk.ReasonOf(err) == "":
		err = errors.New(automation.Capitalize(err.Error()) + ".")
	}
	return res, err
}

func editFields(j *Job) []any {
	return []any{j.Name, j.Schedule, j.Missed, j.Command, j.Args}
}

func (a *app) editAction(_ context.Context, ev pluginsdk.UIEvent, id string) (sdui.Result, error) {
	if _, err := a.registry.Get(ev.WorkspaceID, id); err != nil {
		return sdui.Result{}, err
	}
	return automation.Pushed(routeEdit, id), nil
}

func (a *app) showRun(ctx context.Context, ev pluginsdk.UIEvent, id string) (sdui.Result, error) {
	j, err := a.registry.Get(ev.WorkspaceID, id)
	if err != nil {
		return sdui.Result{}, err
	}
	titles, _ := a.registry.Names(ctx, ev.WorkspaceID, []*Job{j})
	run, err := automation.PickedRun(ev, j.History, runCells(j, titles))
	if err != nil {
		return sdui.Result{}, err
	}
	return automation.PushedRun(routeRun, id, run), nil
}

func (a *app) revealOwner(ctx context.Context, ev pluginsdk.UIEvent, id string) (sdui.Result, error) {
	j, err := a.registry.Get(ev.WorkspaceID, id)
	if err != nil {
		return sdui.Result{}, err
	}
	if j.Owner == "" {
		return sdui.Result{}, fmt.Errorf("job %q has no owner session", id)
	}
	return automation.RevealSession(ctx, a.host, ev.WorkspaceID, j.Owner)
}

func (a *app) openSession(ctx context.Context, ev pluginsdk.UIEvent, _ string) (sdui.Result, error) {
	card, err := automation.EventText(ev)
	if err != nil || !strings.HasPrefix(card, "agt_") {
		return sdui.Result{}, err
	}
	return automation.RevealSession(ctx, a.host, ev.WorkspaceID, card)
}

func (a *app) openRunSession(ctx context.Context, ev pluginsdk.UIEvent, id string) (sdui.Result, error) {
	j, err := a.registry.Get(ev.WorkspaceID, id)
	if err != nil {
		return sdui.Result{}, err
	}
	run, err := automation.FindRun(j.History, ev.Params[automation.ParamRun])
	if err != nil {
		return sdui.Result{}, err
	}
	session := automation.RunSession(j.Command, run)
	if session == "" {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	return automation.RevealSession(ctx, a.host, ev.WorkspaceID, session)
}

func (a *app) duplicateAction(ctx context.Context, ev pluginsdk.UIEvent, id string) (sdui.Result, error) {
	cmd, err := automation.EventCommand(ev, actDuplicate, automation.IDArgs{ID: id})
	if err != nil {
		return sdui.Result{}, err
	}
	copied, err := a.duplicate(ctx, cmd, id)
	if err != nil {
		return sdui.Result{}, err
	}
	res := automation.Pushed(routeJob, copied)
	if ev.Route == routeJob {
		res.Nav = &sdui.Nav{Replace: res.Nav.Push}
	}
	return res, nil
}

func (a *app) duplicate(ctx context.Context, cmd pluginsdk.CommandRun, jobID string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	copyID := automation.NewID(idPrefix, cmd)
	if _, _, ok, err := a.registry.Made(ctx, a.store, cmd, copyID); ok || err != nil {
		return copyID, err
	}
	j, err := a.registry.Lookup(cmd.WorkspaceID, jobID)
	if err != nil {
		return "", err
	}
	c := automation.Reply(j)
	c.ID = copyID
	c.Name += " copy"
	c.Enabled, c.Failures, c.LastError, c.History = false, 0, "", nil
	c.Paused = automation.Pause(nil, a.now(), "")
	if err := a.registry.Sign(cmd, automation.Work{}, c); err != nil {
		return "", err
	}
	return c.ID, a.keep(ctx, c)
}
