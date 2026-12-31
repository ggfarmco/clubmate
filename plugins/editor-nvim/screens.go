package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/tuihost"
)

const (
	routePane = "editor-nvim.pane"
	routeList = "editor-nvim.list"
	paramRoot = "root"
	statusID  = "status"
)

var errRowRoot = errors.New("invalid_params: the value is the root of a row")

func (a *app) addRoutes(h *pluginsdk.Host) {
	h.Route(routePane, func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) { return a.pane(ctx, h, r) })
	h.Route(routeList, func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
		return a.list(ctx, h, r.WorkspaceID)
	})
	h.On(routePane, tuihost.StartAction, func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
		if !ev.IsOwner() {
			return sdui.Result{}, errUserOnly
		}
		_, err := a.host.Start(ctx, h, ev.WorkspaceID, ev.Params[paramRoot])
		return sdui.Result{}, err
	})
	h.On(routePane, tuihost.RestartAction, func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
		if !ev.IsOwner() {
			return sdui.Result{}, errUserOnly
		}
		return sdui.Result{}, a.host.Restart(ctx, h, ev.WorkspaceID, ev.Params[paramRoot], false)
	})
	h.On(routePane, sendAction, func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
		if !ev.IsOwner() {
			return sdui.Result{}, errUserOnly
		}
		return sdui.Result{}, a.sendReview(ctx, h, ev)
	})
	h.On(routeList, actSelect, func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) { return a.selectRow(ctx, h, ev) })
	h.On(routeList, actQuit, func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
		return sdui.Result{}, a.quitRow(ctx, h, ev)
	})
}

func (a *app) pane(ctx context.Context, h *pluginsdk.Host, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	view, e, err := a.host.View(ctx, h, r.WorkspaceID, r.Params[paramRoot])
	if err != nil {
		return sdui.Screen{}, err
	}
	tree := []sdui.Node{view}
	if e != nil {
		if c := connected(e); c != nil {
			go a.offerImport(h, c)
		}
		st := e.X.current()
		review, open := a.fronts.at(e.ID, e.Root)
		line := statusView(st, review, open, a.host.Folders(e.ID))
		line.ID = statusID
		if view.Type == "surface" && st.File != "" {
			view.Props["file"] = st.File
		}
		tree = append(tree, line)
	}
	return sdui.Screen{Tree: sdui.VStack(tree...), Meta: sdui.ScreenMeta{Title: sessionTitle}}, nil
}

func (a *app) list(ctx context.Context, h *pluginsdk.Host, workspaceID string) (sdui.Screen, error) {
	rows, ok := a.keptRows(workspaceID)
	if !ok {
		var err error
		if rows, err = a.readRows(ctx, h, workspaceID); err != nil {
			return sdui.Screen{}, err
		}
	}
	return sdui.Screen{Tree: listView(rows.list, rows.waiting), Meta: sdui.ScreenMeta{Title: "Neovim"}}, nil
}

func (a *app) selectRow(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) (sdui.Result, error) {
	act, err := a.rowOf(ctx, h, ev)
	if err != nil {
		return sdui.Result{}, err
	}
	if act.State == contract.StateNotStarted {
		if err := a.host.StartSoon(ctx, h, ev.WorkspaceID, act.Root); err != nil {
			return sdui.Result{}, err
		}
	}
	return sdui.Result{Nav: &sdui.Nav{Push: &sdui.NavTarget{Route: routePane, Params: sdui.Params{paramRoot: act.Root}, Title: act.Title}}}, nil
}

func (a *app) quitRow(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) error {
	if !ev.IsOwner() {
		return errUserOnly
	}
	act, err := a.rowOf(ctx, h, ev)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, tuihost.RootBudget)
	defer cancel()
	return a.host.CloseRoot(ctx, h, ev.WorkspaceID, act.Root, false, false)
}

func (a *app) rowOf(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) (contract.Activity, error) {
	root := ev.Item
	if root == "" && json.Unmarshal(ev.Value, &root) != nil || root == "" {
		return contract.Activity{}, fmt.Errorf("%s: %w", ev.Action, errRowRoot)
	}
	rows, err := a.readRows(ctx, h, ev.WorkspaceID)
	if err != nil {
		return contract.Activity{}, err
	}
	for _, act := range rows.list {
		if act.Root == root {
			return act, nil
		}
	}
	return contract.Activity{}, pluginsdk.ErrGone
}
