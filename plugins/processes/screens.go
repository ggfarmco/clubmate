package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	routeList    = "processes.list"
	routeProcess = "processes.process"
	paramSession = "session"
	paramFilter  = "filter"

	commandKillOrphans = "processes.kill-orphans"
)

var (
	errUnknownCommand = errors.New("unknown command")
	errNoWorkspace    = errors.New("command needs a workspace")
	errNoExecutable   = errors.New("no executable path for process")
	errUserOnly       = errors.New("only the user does this")
)

type action func(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) error

func (a *app) addRoutes(h *pluginsdk.Host) {
	h.Route(routeList, func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) { return a.list(ctx, h, r) })
	h.Route(routeProcess, func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) { return a.process(ctx, h, r) })
	for _, route := range []string{routeList, routeProcess} {
		h.OnClose(route, func(ctx context.Context, r pluginsdk.ScreenRequest) { a.closed(ctx, h, r) })
	}
	h.On(routeList, selectAction, selectRow)
	for name, act := range map[string]action{orphanKill: a.pressOrphans, autoKill: a.toggleAuto} {
		h.On(routeList, name, a.byOwner(h, act))
	}
	for name, act := range map[string]action{killAction: a.pressKill, revealAction: a.reveal} {
		h.On(routeProcess, name, a.byOwner(h, act))
	}
}

func (a *app) byOwner(h *pluginsdk.Host, act action) pluginsdk.ActionFunc {
	return func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
		if !ev.IsOwner() {
			return sdui.Result{}, fmt.Errorf("%s: %w", ev.Action, errUserOnly)
		}
		return sdui.Result{}, act(ctx, h, ev)
	}
}

func (a *app) list(ctx context.Context, h *pluginsdk.Host, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	s, err := a.sampled(ctx, h, sampleFresh)
	if err != nil {
		return sdui.Screen{}, err
	}
	all := s.of(r.WorkspaceID)
	m := viewModel{
		nodes: all.nodes, groups: all.sessions, filter: r.Params[paramFilter], session: r.Params[paramSession],
		auto: a.autoKills(r.WorkspaceID), scope: allTitle, totalKey: workspaceKey(r.WorkspaceID), hist: a.hist, memKiB: a.memKiB, now: time.Now(),
	}
	if id := m.session; id != "" && id != allID {
		i := slices.IndexFunc(all.sessions, func(g group) bool { return g.ID == id })
		if i < 0 {
			return sdui.Screen{}, pluginsdk.ErrGone
		}
		m.scope, m.totalKey, m.groups = all.sessions[i].Title, sessionKey(id), all.sessions[i:i+1]
		m.nodes = slices.DeleteFunc(slices.Clone(all.nodes), func(n pluginsdk.ProcessNode) bool { return n.SessionID != id })
	}
	a.histMu.Lock()
	defer a.histMu.Unlock()
	rows, depth := m.rows()
	table := m.page(rows, a.shows(r, depth))
	screen := m.screen(table)
	if m.session == "" {
		groups := groupsView(all.sessions, all.nodes)
		groups.When, table.When = &sdui.When{Input: "touch"}, &sdui.When{Input: "pointer"}
		screen.Tree, screen.Meta.Title = sdui.VStack(groups, table), "Processes"
	}
	return screen, nil
}

func (a *app) process(ctx context.Context, h *pluginsdk.Host, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	ref, err := refOfParams(r.Params)
	if err != nil {
		return sdui.Screen{}, err
	}
	s, err := a.sampled(ctx, h, sampleFresh)
	if err != nil {
		return sdui.Screen{}, err
	}
	nodes := s.of(r.WorkspaceID).nodes
	n, ok := ref.in(nodes)
	if !ok {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	a.shows(r, 0)
	return sdui.Screen{Tree: processView(n, nodes, time.Now()), Meta: sdui.ScreenMeta{Title: n.Process.Comm}}, nil
}

func selectRow(_ context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	id := ev.Item
	if id == "" {
		if err := json.Unmarshal(ev.Value, &id); err != nil {
			return sdui.Result{}, fmt.Errorf("%s value: %w", ev.Action, err)
		}
	}
	if id == moreID || strings.HasPrefix(id, groupPrefix) {
		return sdui.Result{}, nil
	}
	ref, err := refOfRow(id)
	if err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{Nav: &sdui.Nav{Push: &sdui.NavTarget{Route: routeProcess, Params: ref.params()}}}, nil
}

func refOfEvent(ev pluginsdk.UIEvent) (procRef, error) {
	var value sdui.Params
	if err := json.Unmarshal(ev.Value, &value); err != nil {
		return procRef{}, fmt.Errorf("%w: %w", errNoRef, err)
	}
	return refOfParams(value)
}

func (a *app) pressKill(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) error {
	ref, err := refOfEvent(ev)
	if err != nil {
		return err
	}
	if err := a.killTree(ctx, h, ev.WorkspaceID, ref); err != nil {
		return err
	}
	a.again(ctx, h, ev.WorkspaceID)
	return nil
}

func (a *app) pressOrphans(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) error {
	var scope orphanScope
	if err := json.Unmarshal(ev.Value, &scope); err != nil {
		return fmt.Errorf("%s value: %w", ev.Action, err)
	}
	if _, err := killOrphans(ctx, h, ev.WorkspaceID, scope); err != nil {
		return err
	}
	a.again(ctx, h, ev.WorkspaceID)
	return nil
}

func (a *app) toggleAuto(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) error {
	var on *bool
	if err := json.Unmarshal(ev.Value, &on); err != nil || on == nil {
		return fmt.Errorf("invalid_params: %s takes true or false", ev.Action)
	}
	if err := a.setAutoKill(ctx, h, ev.WorkspaceID, *on); err != nil {
		return err
	}
	a.redraw(ctx, h, ev.WorkspaceID)
	return nil
}

func (a *app) reveal(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) error {
	ref, err := refOfEvent(ev)
	if err != nil {
		return err
	}
	s, err := a.sampled(ctx, h, sampleFresh)
	if err != nil {
		return err
	}
	n, ok := ref.in(s.of(ev.WorkspaceID).nodes)
	if !ok {
		return pluginsdk.ErrGone
	}
	path := executable(n)
	if path == "" {
		return fmt.Errorf("%w: %d", errNoExecutable, ref.pid)
	}
	return exec.CommandContext(ctx, "/usr/bin/open", "-R", path).Run()
}

func (a *app) again(ctx context.Context, h *pluginsdk.Host, workspaceID string) {
	_, err := a.sampled(ctx, h, 0)
	logError("process sample", err)
	a.redraw(ctx, h, workspaceID)
}

func (a *app) command(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	if cmd.ID != commandKillOrphans {
		return nil, fmt.Errorf("%w: %q", errUnknownCommand, cmd.ID)
	}
	if cmd.WorkspaceID == "" {
		return nil, errNoWorkspace
	}
	var scope orphanScope
	if len(cmd.Args) > 0 {
		if err := json.Unmarshal(cmd.Args, &scope); err != nil {
			return nil, fmt.Errorf("%s args: %w", cmd.ID, err)
		}
	}
	if _, err := killOrphans(ctx, h, cmd.WorkspaceID, scope); err != nil {
		return nil, err
	}
	a.again(ctx, h, cmd.WorkspaceID)
	return nil, nil
}
