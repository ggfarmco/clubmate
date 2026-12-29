package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	routeList     = "terminals.list"
	routeTerminal = "terminals.terminal"
	paramID       = "id"

	actionNew     = "new"
	actionOpened  = "opened"
	actionClose   = "close"
	actionRestart = "restart"
)

type actionValue struct {
	ID   string `json:"id"`
	Bell int64  `json:"bell"`
}

func (a *app) addRoutes(h *pluginsdk.Host) {
	h.Route(routeList, func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
		list, err := a.terminals(ctx, h, r.WorkspaceID)
		return sdui.Screen{Tree: listView(list, time.Now()), Meta: sdui.ScreenMeta{Title: "Terminals"}}, err
	})
	h.Route(routeTerminal, func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
		return a.terminal(ctx, h, r)
	})
	h.On(routeList, actionNew, func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) { return a.pressNew(ctx, h, ev) })
	h.On(routeTerminal, actionOpened, onTerminal(func(ctx context.Context, ws string, v actionValue) error { return a.looked(ctx, h, ws, v.ID, v.Bell) }))
	h.On(routeTerminal, actionRestart, onTerminal(func(ctx context.Context, ws string, v actionValue) error { return a.restart(ctx, h, ws, v.ID, true) }))
	h.On(routeTerminal, actionClose, onTerminal(func(ctx context.Context, ws string, v actionValue) error {
		return a.close(ctx, h, ws, v.ID)
	}))
}

func onTerminal(act func(ctx context.Context, workspaceID string, v actionValue) error) pluginsdk.ActionFunc {
	return func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
		if !ev.IsOwner() {
			return sdui.Result{}, fmt.Errorf("%w: ui event %s", errUserOnly, ev.Action)
		}
		var v actionValue
		if err := json.Unmarshal(ev.Value, &v); err != nil {
			return sdui.Result{}, fmt.Errorf("%s: %w: %w", ev.Action, errNoTerminal, err)
		}
		if v.ID == "" {
			return sdui.Result{}, errNoTerminal
		}
		return sdui.Result{}, act(ctx, ev.WorkspaceID, v)
	}
}

func (a *app) terminal(ctx context.Context, h *pluginsdk.Host, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	id := r.Params[paramID]
	if id == "" {
		return sdui.Screen{}, errNoTerminal
	}
	list, err := a.terminals(ctx, h, r.WorkspaceID)
	if err != nil {
		return sdui.Screen{}, err
	}
	i := slices.IndexFunc(list, func(t terminal) bool { return t.ID == id || t.Session == id })
	if i < 0 {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	return sdui.Screen{Tree: terminalView(list[i]), Meta: sdui.ScreenMeta{Title: list[i].Title}}, nil
}

func (a *app) pressNew(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) (sdui.Result, error) {
	if !ev.IsOwner() {
		return sdui.Result{}, fmt.Errorf("%w: ui event %s", errUserOnly, ev.Action)
	}
	made, title, err := a.add(ctx, h, ev.WorkspaceID, newArgs{}, true, userOwner())
	if err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{Nav: &sdui.Nav{Push: &sdui.NavTarget{Route: routeTerminal, Params: sdui.Params{paramID: made.ID}, Title: title}}}, nil
}
