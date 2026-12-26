package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/automation"
)

const (
	routeList    = "triggers.list"
	routeTrigger = automation.RouteTrigger
	routeRun     = "triggers.run"
)

var routes = []string{routeList, routeTrigger, routeRun}

func (a *app) addRoutes(h *pluginsdk.Host) {
	screens := automation.Screens{Host: h, Ready: a.ready, Flush: a.registry.Flush}
	for route, draw := range map[string]pluginsdk.ScreenFunc{routeList: a.listScreen, routeTrigger: a.triggerScreen, routeRun: a.runScreen} {
		screens.Route(route, draw)
	}
	on := screens.On
	for _, route := range []string{routeList, routeTrigger} {
		on(route, automation.ActRun, a.runAction)
		on(route, automation.ActPause, automation.CommandAction(cmdid.TriggersPause, a.command))
		on(route, automation.ActResume, automation.CommandAction(cmdid.TriggersResume, a.command))
		on(route, automation.ActDelete, a.deleteAction)
	}
	on(routeTrigger, agentpick.Action, a.agentAction)
	on(routeTrigger, automation.ActAsk, automation.AskAction(a.askAgent))
	on(routeTrigger, actGraph, a.openGraph)
	on(routeTrigger, automation.ActOpen, a.openCard)
	on(routeTrigger, actOpenEdge, a.openCard)
	on(routeTrigger, actOpenSession, a.openSession)
	on(routeTrigger, automation.ActShowRun, a.showRun)
	on(routeTrigger, actOpenMove, a.showRun)
	on(routeRun, actOpenSession, a.openSession)
}

func (a *app) listScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	triggers := a.registry.InWorkspace(r.WorkspaceID)
	first := automation.HelpID
	if len(triggers) > 0 {
		first = triggers[0].ID
	}
	return sdui.Screen{Tree: listView(triggers, a.titles(ctx, r.WorkspaceID, triggers)), Meta: sdui.ScreenMeta{Title: "Triggers", DefaultParam: first}}, nil
}

func (a *app) triggerScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	triggers := a.registry.InWorkspace(r.WorkspaceID)
	if r.Params[automation.ParamID] == automation.HelpID {
		return sdui.Screen{Tree: helpView(triggers), Meta: sdui.ScreenMeta{Title: helpTitle}}, nil
	}
	t, err := a.registry.Get(r.WorkspaceID, r.Params[automation.ParamID])
	if err != nil {
		return sdui.Screen{}, err
	}
	var cat agentpick.Catalog
	if t.Command == agentNewCommand {
		cat = a.catalog(ctx, r.WorkspaceID, t.Owner)
	}
	return sdui.Screen{
		Tree: triggerView(t, triggers, a.titles(ctx, r.WorkspaceID, triggers), a.shape(r.WorkspaceID, t), cat), State: automation.DetailState(), Meta: sdui.ScreenMeta{Title: t.Name},
	}, nil
}

func (a *app) runScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	t, run, err := a.runOf(r.WorkspaceID, r.Params[automation.ParamID], r.Params[automation.ParamRun])
	if err != nil {
		return sdui.Screen{}, err
	}
	titles := chainTitles(t, a.titles(ctx, r.WorkspaceID, []*Trigger{t}))
	var actions []sdui.Node
	if titles[runSession(t, run)] != "" {
		actions = append(actions, automation.ActionNode(t.ID, automation.DetailAction{Action: actOpenSession, Label: "Open session", Icon: agentIcon, Variant: sdui.VariantGhost}))
	}
	event := []sdui.Node{automation.Property("Event", eventWords(run, titles), "")}
	return sdui.Screen{Tree: automation.RunPage(t.Action(), headerIcon(t), run, time.Local, titles, event, actions...), Meta: sdui.ScreenMeta{Title: t.Name + " / Run"}}, nil
}

func (a *app) runOf(workspace, id, run string) (*Trigger, Run, error) {
	t, err := a.registry.Get(workspace, id)
	if err != nil {
		return nil, Run{}, err
	}
	r, err := automation.FindRun(t.History, run)
	return t, r, err
}

func (a *app) titles(ctx context.Context, workspace string, triggers []*Trigger) map[string]string {
	titles := a.registry.Titles(ctx, workspace, triggers)
	for _, t := range triggers {
		if t.Run != "" && t.RunTitle != "" {
			titles[t.Run] = cmp.Or(titles[t.Run], t.RunTitle)
		}
	}
	return titles
}

func (a *app) deleteAction(ctx context.Context, ev pluginsdk.UIEvent, id string) (sdui.Result, error) {
	res, err := automation.CommandAction(cmdid.TriggersDelete, a.command)(ctx, ev, id)
	if err == nil && ev.Route == routeTrigger {
		res.Nav = &sdui.Nav{Pop: true}
	}
	return res, err
}

func (a *app) runAction(ctx context.Context, ev pluginsdk.UIEvent, id string) (sdui.Result, error) {
	if _, err := a.registry.Authorized(ctx, pluginsdk.CommandRun{WorkspaceID: ev.WorkspaceID, Agent: ev.Agent, Caller: ev.Caller}, id); err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{}, a.runNow(context.WithoutCancel(ctx), ev.WorkspaceID, id)
}

func (a *app) agentAction(ctx context.Context, ev pluginsdk.UIEvent, id string) (sdui.Result, error) {
	pick, err := agentpick.PickedSeen(ev.Value)
	if err != nil {
		return sdui.Result{}, err
	}
	cmd, err := automation.EventCommand(ev, cmdid.TriggersUpdate, automation.IDArgs{ID: id})
	if err != nil {
		return sdui.Result{}, err
	}
	t, err := a.registry.Mutate(ctx, cmd, id, automation.Guard[*Trigger]{Seen: ev.Seen, Fields: pickFields}, func(t *Trigger) error {
		if t.Command != agentNewCommand || t.Run != "" {
			return fmt.Errorf("the agent of the trigger %q cannot be picked", t.Name)
		}
		fields := map[string]any{}
		if err := json.Unmarshal(t.Args, &fields); err != nil {
			return err
		}
		pick.Apply(fields)
		raw, err := json.Marshal(fields)
		if err != nil {
			return err
		}
		return a.apply(ctx, t, triggerArgs{Args: string(raw)})
	})
	if err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{Value: map[string]string{"seen": automation.SeenOf(t, pickFields)}}, nil
}

func pickFields(t *Trigger) []any {
	return agentpick.SeenFields(t.Command, t.Args)
}

func (a *app) openGraph(ctx context.Context, ev pluginsdk.UIEvent, id string) (sdui.Result, error) {
	t, err := a.registry.Get(ev.WorkspaceID, id)
	if err != nil {
		return sdui.Result{}, err
	}
	if t.Run == "" {
		return sdui.Result{}, fmt.Errorf("trigger %q was not created by a graph", id)
	}
	if err := a.host.RunCommand(ctx, cmdid.AgentsGraphReveal, ev.WorkspaceID, automation.IDArgs{ID: t.Run}, nil); err != nil {
		return sdui.Result{}, fmt.Errorf("open graph run %s: %w", t.Run, err)
	}
	return sdui.Result{}, nil
}

func (a *app) openCard(ctx context.Context, ev pluginsdk.UIEvent, _ string) (sdui.Result, error) {
	card, err := automation.EventText(ev)
	if err != nil {
		return sdui.Result{}, err
	}
	if strings.HasPrefix(card, sessionPrefix) {
		return automation.RevealSession(ctx, a.host, ev.WorkspaceID, card)
	}
	if !strings.HasPrefix(card, idPrefix+"_") {
		return sdui.Result{}, nil
	}
	if _, err := a.registry.Get(ev.WorkspaceID, card); err != nil {
		return sdui.Result{}, err
	}
	return automation.Pushed(routeTrigger, card), nil
}

func (a *app) openSession(ctx context.Context, ev pluginsdk.UIEvent, id string) (sdui.Result, error) {
	run := ev.Params[automation.ParamRun]
	if ev.Route == routeTrigger {
		var err error
		if run, err = automation.EventText(ev); err != nil {
			return sdui.Result{}, err
		}
	}
	t, r, err := a.runOf(ev.WorkspaceID, id, run)
	if err != nil {
		return sdui.Result{}, err
	}
	session := runSession(t, r)
	if session == "" {
		return sdui.Result{}, errors.New("this run has no session")
	}
	return automation.RevealSession(ctx, a.host, ev.WorkspaceID, session)
}

func (a *app) showRun(ctx context.Context, ev pluginsdk.UIEvent, id string) (sdui.Result, error) {
	t, err := a.registry.Get(ev.WorkspaceID, id)
	if err != nil {
		return sdui.Result{}, err
	}
	run, err := automation.PickedRun(ev, t.History, runCells(t, chainTitles(t, a.titles(ctx, ev.WorkspaceID, []*Trigger{t}))))
	if err != nil {
		return sdui.Result{}, err
	}
	return automation.PushedRun(routeRun, id, run), nil
}
