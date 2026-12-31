package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/automation"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
)

const (
	routeList = "hooks.list"
	routeEdit = "hooks.edit"

	paramProject = "project"
	paramEvent   = "event"
	paramHook    = "hook"
	paramSearch  = "search"
	valueSeen    = "seen"

	cmdNew       = "hooks.new"
	allowWait    = 2 * time.Minute
	revealWait   = 5 * time.Second
	listFresh    = 2 * time.Second
	refreshWait  = 30 * time.Second
	defaultEvent = "PreToolUse"
	savedKey     = "saved"
)

var (
	errHookGone    = pluginsdk.WithReason(contract.ReasonGone, errors.New("this hook is not on the list any more"))
	errNotEditable = errors.New("this hook cannot be edited here")
	errTurnOnFirst = errors.New("turn it on first")
	errNoHook      = errors.New("invalid_params: the action names no hook, project and seen")
	errNoTarget    = errors.New("invalid_params: name the project or the event whose scripts to allow, not both")
	errSaveUnknown = pluginsdk.WithReason(contract.ReasonUnknown, errors.New("Clubmate stopped during this save: look at the list before you save again"))
)

var reveal = func(ctx context.Context, path string) error {
	ctx, cancel := context.WithTimeout(ctx, revealWait)
	defer cancel()
	return exec.CommandContext(ctx, "/usr/bin/open", "-R", path).Run()
}

type listKey struct{ workspace, project string }

type listing struct {
	reply ListReply
	at    time.Time
}

type listCache struct {
	mu     sync.Mutex
	lists  map[listKey]listing
	reads  map[listKey]*sync.Mutex
	change map[string]int
}

func (c *listCache) get(key listKey) (got listing, found bool, change int, read *sync.Mutex) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lists == nil {
		c.lists, c.reads, c.change = map[listKey]listing{}, map[listKey]*sync.Mutex{}, map[string]int{}
	}
	if c.reads[key] == nil {
		c.reads[key] = &sync.Mutex{}
	}
	got, found = c.lists[key]
	return got, found, c.change[key.workspace], c.reads[key]
}

func (c *listCache) keep(key listKey, l listing, change int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.change[key.workspace] == change {
		c.lists[key] = l
	}
}

func (c *listCache) drop(workspace string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.change == nil {
		return
	}
	c.change[workspace]++
	maps.DeleteFunc(c.lists, func(key listKey, _ listing) bool { return key.workspace == workspace })
}

func (c *listCache) workspaces() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]bool{}
	for key := range c.reads {
		out[key.workspace] = true
	}
	return slices.Collect(maps.Keys(out))
}

// listed gives the last list that was read, so a drawing waits for the files only the first time; an old one is read again behind it.
func (a *app) listed(ctx context.Context, workspace, project string) (ListReply, error) {
	key := listKey{workspace, project}
	got, found, _, _ := a.lists.get(key)
	if !found {
		return a.read(ctx, key, time.Now())
	}
	if time.Since(got.at) > listFresh {
		go a.refreshList(context.WithoutCancel(ctx), key, got.reply)
	}
	return got.reply, nil
}

func (a *app) read(ctx context.Context, key listKey, since time.Time) (ListReply, error) {
	_, _, _, lock := a.lists.get(key)
	lock.Lock()
	defer lock.Unlock()
	got, found, change, _ := a.lists.get(key)
	if found && got.at.After(since) {
		return got.reply, nil
	}
	reply, err := a.readList(ctx, key.workspace, key.project)
	if err != nil {
		return ListReply{}, err
	}
	a.lists.keep(key, listing{reply: reply, at: time.Now()}, change)
	return reply, nil
}

func (a *app) refreshList(ctx context.Context, key listKey, shown ListReply) {
	ctx, cancel := context.WithTimeout(ctx, refreshWait)
	defer cancel()
	reply, err := a.read(ctx, key, time.Now().Add(-listFresh))
	if err != nil {
		if pluginsdk.ReasonOf(err) == contract.ReasonGone {
			a.changed(ctx, key.workspace)
		}
		logError("read the hooks", err)
		return
	}
	was, _ := json.Marshal(shown)
	now, _ := json.Marshal(reply)
	if string(was) != string(now) {
		a.redraw(ctx, key.workspace)
	}
}

func (a *app) changed(ctx context.Context, workspace string) {
	a.lists.drop(workspace)
	a.redraw(ctx, workspace)
}

func (a *app) redraw(ctx context.Context, workspace string) {
	for _, route := range []string{routeList, routeEdit} {
		logError("draw "+route, a.h.Invalidate(ctx, workspace, route, nil))
	}
}

func (a *app) redrawAll(ctx context.Context) {
	for _, workspace := range a.lists.workspaces() {
		a.redraw(ctx, workspace)
	}
}

func (a *app) addRoutes(h *pluginsdk.Host) {
	h.Route(routeList, a.listScreen)
	h.Route(routeEdit, a.editScreen)
	h.On(routeList, actToggle, a.pressToggle)
	h.On(routeList, actDelete, a.pressDelete)
	h.On(routeList, actAllow, a.pressAllow)
	h.On(routeList, actReveal, a.pressReveal)
	h.On(routeList, actNvim, a.pressOpen)
	h.On(routeEdit, actSave, a.pressSave)
}

func (a *app) listScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	reply, err := a.listed(ctx, r.WorkspaceID, r.Params[paramProject])
	if err != nil {
		return sdui.Screen{}, err
	}
	p := page{reply: reply, params: r.Params, event: pickedEvent(reply, r.Params[paramEvent]), now: time.Now()}
	editors := a.editors.State()
	p.openIn, _ = editors.FileLabel("Open in")
	p.openTip = editors.FileHint("Open in")
	return sdui.Screen{Tree: p.view(), Meta: sdui.ScreenMeta{Title: "Hooks"}}, nil
}

func (a *app) editScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	reply, err := a.listed(ctx, r.WorkspaceID, r.Params[paramProject])
	if err != nil {
		return sdui.Screen{}, err
	}
	f, err := formOf(reply, r.Params)
	if err != nil {
		return sdui.Screen{}, err
	}
	return sdui.Screen{Tree: f.view(), State: f.state(), Meta: sdui.ScreenMeta{Title: f.title()}}, nil
}

func pickedEvent(reply ListReply, want string) string {
	if _, ok := findEvent(reply, want); ok {
		return want
	}
	for _, ev := range reply.Events {
		if slices.ContainsFunc(ev.Hooks, func(r Row) bool { return yours(r) || r.Source == sourceMac || r.Source == sourceWorkspace }) {
			return ev.ID
		}
	}
	return ""
}

func findRow(reply ListReply, id string) (EventRow, Row, bool) {
	for _, ev := range reply.Events {
		if r, ok := pickedRow(ev.Hooks, id); ok {
			return ev, r, true
		}
	}
	return EventRow{}, Row{}, false
}

func (a *app) busEvent(ctx context.Context, _ *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	a.editors.Handle(ev.Topic, ev.Payload)
	if ev.Workspace != "" {
		a.changed(ctx, ev.Workspace)
	}
}

func subscribeWorkspaces(ctx context.Context, h *pluginsdk.Host) (since int64, err error) {
	ready, err := h.Publish(ctx, h.PluginID()+".ready", nil)
	if err != nil {
		return 0, err
	}
	for _, topic := range []string{contract.TopicWorkspaceCreated, contract.TopicWorkspaceUpdated} {
		if _, err := h.Subscribe(ctx, topic, ready.Seq); err != nil {
			return 0, err
		}
	}
	return ready.Seq, nil
}

type press struct {
	Project *string `json:"project"`
	Hook    string  `json:"hook"`
	Event   string  `json:"event"`
	Seen    string  `json:"seen"`
}

func pressOf(ev pluginsdk.UIEvent) (press, error) {
	var p press
	if err := json.Unmarshal(ev.Value, &p); err != nil {
		return press{}, fmt.Errorf("invalid_params: %s value: %w", ev.Action, err)
	}
	return p, nil
}

func hookPress(ev pluginsdk.UIEvent) (idArgs, error) {
	p, err := pressOf(ev)
	if err != nil {
		return idArgs{}, err
	}
	if p.Project == nil || p.Hook == "" || p.Seen == "" {
		return idArgs{}, errNoHook
	}
	return idArgs{Project: *p.Project, ID: p.Hook, Seen: p.Seen}, nil
}

func (a *app) change(ctx context.Context, ev pluginsdk.UIEvent, command string, args any) (any, error) {
	cmd, err := automation.EventCommand(ev, command, args)
	if err != nil {
		return nil, err
	}
	out, err := a.command(ctx, nil, cmd)
	if reason := pluginsdk.ReasonOf(err); reason == contract.ReasonGone || reason == contract.ReasonStale {
		a.changed(ctx, ev.WorkspaceID)
	}
	return out, err
}

func pickHook(ev pluginsdk.UIEvent, id string) sdui.Result {
	return sdui.Result{Nav: &sdui.Nav{Replace: &sdui.NavTarget{Route: routeList, Params: withParam(ev.Params, paramHook, id)}}}
}

func withParam(params sdui.Params, name, value string) sdui.Params {
	out := maps.Clone(params)
	if out == nil {
		out = sdui.Params{}
	}
	out[name] = value
	if value == "" {
		delete(out, name)
	}
	return out
}

func (a *app) pressToggle(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	args, err := hookPress(ev)
	if err != nil {
		return sdui.Result{}, err
	}
	out, err := a.change(ctx, ev, cmdToggle, args)
	if err != nil {
		return sdui.Result{}, err
	}
	reply, _ := out.(toggleReply)
	return pickHook(ev, reply.ID), nil
}

func (a *app) pressDelete(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	args, err := hookPress(ev)
	if err != nil {
		return sdui.Result{}, err
	}
	if _, err := a.change(ctx, ev, cmdDelete, args); err != nil {
		return sdui.Result{}, err
	}
	if ev.Params[paramHook] != args.ID {
		return sdui.Result{}, nil
	}
	return pickHook(ev, ""), nil
}

func (a *app) rowOf(ctx context.Context, ev pluginsdk.UIEvent) (Row, error) {
	args, err := hookPress(ev)
	if err != nil {
		return Row{}, err
	}
	reply, err := a.listed(ctx, ev.WorkspaceID, args.Project)
	if err != nil {
		return Row{}, err
	}
	_, row, ok := findRow(reply, args.ID)
	if !ok || row.Path == "" {
		return Row{}, errHookGone
	}
	return row, nil
}

func (a *app) pressReveal(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	row, err := a.rowOf(ctx, ev)
	if err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{}, reveal(ctx, row.Path)
}

func (a *app) pressOpen(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	row, err := a.rowOf(ctx, ev)
	if err != nil {
		return sdui.Result{}, err
	}
	out, err := editorcall.Open(ctx, a.h, ev, editorapi.OpenArgs{Path: row.Path, Focus: true})
	return sdui.Result{Value: out}, err
}

// pressAllow answers before the user does: the dialog can wait for longer than a press may.
func (a *app) pressAllow(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	p, err := pressOf(ev)
	if err != nil {
		return sdui.Result{}, err
	}
	args := allowArgs{Event: p.Event}
	if p.Project != nil {
		args.Project = *p.Project
	}
	if (args.Project == "") == (args.Event == "") {
		return sdui.Result{}, errNoTarget
	}
	cmd, err := automation.EventCommand(ev, cmdAllow, args)
	if err != nil {
		return sdui.Result{}, err
	}
	if err := errors.Join(userOnly(cmd), a.checkAllow(ctx, ev.WorkspaceID, args)); err != nil {
		return sdui.Result{}, err
	}
	key := strings.Join([]string{"allow", ev.WorkspaceID, args.Project, args.Event}, "\x00")
	if !a.claim(key) {
		return sdui.Result{}, nil
	}
	go func() {
		defer a.release(key)
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), allowWait)
		defer cancel()
		_, err := a.command(ctx, nil, cmd)
		logError("allow", err)
	}()
	return sdui.Result{}, nil
}

func (a *app) checkAllow(ctx context.Context, workspace string, args allowArgs) error {
	if args.Event != "" {
		_, err := a.localFile(workspace, args.Event)
		return err
	}
	_, _, err := a.pickProject(ctx, workspace, args.Project)
	return err
}

func (a *app) pressSave(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	args, err := formArgs(ev.Value)
	if err != nil {
		return sdui.Result{}, sentenceError(err)
	}
	err = a.once(ctx, ev.RequestID, func() error {
		_, err := a.change(ctx, ev, cmdSave, args)
		return err
	})
	if pluginsdk.ReasonOf(err) == contract.ReasonStale {
		return sdui.Result{}, a.staleForm(ctx, ev, args, err)
	}
	if err != nil {
		return sdui.Result{}, sentenceError(err)
	}
	return sdui.Result{Nav: &sdui.Nav{Pop: true}}, nil
}

func (a *app) staleForm(ctx context.Context, ev pluginsdk.UIEvent, args saveArgs, err error) error {
	reply, listErr := a.listed(ctx, ev.WorkspaceID, args.Project)
	event, row, ok := findRow(reply, args.Replace)
	if listErr != nil || !ok {
		return sentenceError(err)
	}
	current := map[string]any{valueSeen: seenOf(row)}
	for id, value := range formValues(event, &row) {
		current[id] = value
	}
	return pluginsdk.Stale(sentenceError(err), current)
}

// once keeps the id of a save next to the hooks: a client that lost the answer sends the same save again.
func (a *app) once(ctx context.Context, request string, save func() error) error {
	if request == "" {
		return save()
	}
	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	var list []pluginsdk.Applied
	if _, err := a.h.StorageGet(ctx, savedKey, &list); err != nil {
		return err
	}
	switch pluginsdk.AppliedState(list, request) {
	case pluginsdk.AppliedDone:
		return nil
	case pluginsdk.AppliedStarted:
		return errSaveUnknown
	}
	if err := a.h.StorageSet(ctx, savedKey, pluginsdk.StartApplied(list, request, time.Now())); err != nil {
		return err
	}
	err := save()
	if err == nil {
		list = pluginsdk.FinishApplied(pluginsdk.StartApplied(list, request, time.Now()), request)
	}
	ctx, cancel := detached(ctx)
	defer cancel()
	logError("keep the save", a.h.StorageSet(ctx, savedKey, list))
	return err
}

func (a *app) newHook(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if err := userOnly(cmd); err != nil {
		return nil, err
	}
	params := sdui.Params{}
	open, err := a.h.ClientScreens(ctx, cmd.By.Device)
	logError("what the app shows", err)
	for _, s := range open {
		if s.Workspace == cmd.WorkspaceID && s.Route == routeList {
			for _, name := range []string{paramProject, paramEvent} {
				if v := s.Params[name]; v != "" {
					params[name] = v
				}
			}
			break
		}
	}
	return nil, a.h.ShowPlace(ctx, cmd.WorkspaceID, routeEdit, params)
}
