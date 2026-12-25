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
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/hooks/claudehooks"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
)

const (
	cmdNew       = "hooks.new"
	allowWait    = 2 * time.Minute
	revealWait   = 5 * time.Second
	renderWait   = 30 * time.Second
	defaultEvent = "PreToolUse"
)

var (
	errNotEditable = errors.New("this hook cannot be edited here")
	errTurnOnFirst = errors.New("turn it on first")
	errNoRow       = errors.New("this hook is not on the list any more")
	errNoDraft     = errors.New("no form is open")
	errOffSheet    = errors.New("no hook is waiting to be turned off")
)

var reveal = func(ctx context.Context, path string) error {
	ctx, cancel := context.WithTimeout(ctx, revealWait)
	defer cancel()
	return exec.CommandContext(ctx, "/usr/bin/open", "-R", path).Run()
}

type screens struct {
	views map[string]*viewState
	last  map[string]ListReply
}

func (a *app) state(ws string) viewState {
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	st, ok := a.screen.views[ws]
	if !ok {
		return viewState{Folded: map[string]bool{}}
	}
	out := *st
	out.Folded = maps.Clone(st.Folded)
	if out.Folded == nil {
		out.Folded = map[string]bool{}
	}
	if st.Form != nil {
		form := *st.Form
		form.Values = maps.Clone(st.Form.Values)
		out.Form = &form
	}
	return out
}

func (a *app) update(ws string, fn func(*viewState)) {
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	if a.screen.views == nil {
		a.screen.views = map[string]*viewState{}
	}
	st, ok := a.screen.views[ws]
	if !ok {
		st = &viewState{Folded: map[string]bool{}}
		a.screen.views[ws] = st
	}
	if st.Folded == nil {
		st.Folded = map[string]bool{}
	}
	fn(st)
}

func (a *app) remember(ws string, reply ListReply) {
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	if a.screen.last == nil {
		a.screen.last = map[string]ListReply{}
	}
	a.screen.last[ws] = reply
}

func (a *app) cached(ws string) ListReply {
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	return a.screen.last[ws]
}

func (a *app) snapshot(ctx context.Context, ws, project string) (ListReply, error) {
	raw, err := json.Marshal(listArgs{Project: project})
	if err != nil {
		return ListReply{}, err
	}
	out, err := a.list(ctx, pluginsdk.CommandRun{ID: cmdList, WorkspaceID: ws, Args: raw})
	if err != nil && project != "" {
		return a.snapshot(ctx, ws, "")
	}
	if err != nil {
		return ListReply{}, err
	}
	reply, _ := out.(ListReply)
	a.remember(ws, reply)
	return reply, nil
}

func resolve(reply ListReply, st viewState) viewState {
	if _, ok := findEvent(reply, st.Event); ok {
		return st
	}
	st.Event, st.Row = "", ""
	if !hasYours(reply) {
		return st
	}
	for _, ev := range reply.Events {
		if slices.ContainsFunc(ev.Hooks, func(r Row) bool { return yours(r) || r.Source == sourceMac || r.Source == sourceWorkspace }) {
			st.Event = ev.ID
			return st
		}
	}
	return st
}

func (a *app) renderWorkspace(ctx context.Context, ws string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), renderWait)
	defer cancel()
	st := a.state(ws)
	reply, err := a.snapshot(ctx, ws, st.Project)
	if err != nil {
		return fmt.Errorf("render %s: %w", ws, err)
	}
	st = resolve(reply, st)
	if _, err := a.h.Render(ctx, ws, sidebarSlot, sidebarView(reply, st)); err != nil {
		return fmt.Errorf("render %s: %w", ws, err)
	}
	st.OpenIn, _ = a.editors.State().FileLabel("Open in")
	if _, err := a.h.Render(ctx, ws, mainSlot, mainView(reply, st, time.Now())); err != nil {
		return fmt.Errorf("render %s: %w", ws, err)
	}
	return nil
}

func (a *app) renderAll(ctx context.Context, h *pluginsdk.Host) {
	list, err := h.ListWorkspaces(ctx)
	if err != nil {
		logError("list workspaces", err)
		return
	}
	for _, w := range list {
		logError("render", a.renderWorkspace(ctx, w.ID))
	}
}

func (a *app) busEvent(ctx context.Context, _ *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	a.editors.Handle(ev.Topic, ev.Payload)
	if ev.Workspace == "" {
		return
	}
	logError("render", a.renderWorkspace(ctx, ev.Workspace))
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

func decodeString(ev pluginsdk.UIEvent) string {
	var s string
	_ = json.Unmarshal(ev.Value, &s)
	return s
}

func (a *app) uiEvent(ctx context.Context, _ *pluginsdk.Host, ev pluginsdk.UIEvent) (any, error) {
	if ev.Slot != sidebarSlot && ev.Slot != mainSlot {
		return nil, nil
	}
	if id, ok := strings.CutPrefix(ev.NodeID, actNvim+"/"); ok && ev.Action == actNvim {
		return a.openRow(ctx, ev, id)
	}
	err := a.handle(ctx, ev)
	logError("render", a.renderWorkspace(ctx, ev.WorkspaceID))
	return nil, err
}

func (a *app) handle(ctx context.Context, ev pluginsdk.UIEvent) error {
	ws := ev.WorkspaceID
	switch ev.Action {
	case actSearch:
		a.update(ws, func(st *viewState) { st.Search = decodeString(ev) })
		return nil
	case actProject:
		project := decodeString(ev)
		a.update(ws, func(st *viewState) { st.Project, st.Row, st.Form, st.Off = project, "", nil, "" })
		return nil
	case "select":
		return a.selectNode(ws, ev)
	case "expand", "collapse":
		id := strings.TrimPrefix(decodeString(ev), groupPrefix)
		a.update(ws, func(st *viewState) { st.Folded[id] = ev.Action == "collapse" })
		return nil
	case actNew:
		return a.openNew(ws)
	case actDraft:
		return a.draft(ws, ev)
	case actCancel:
		a.update(ws, func(st *viewState) { st.Form = nil })
		return nil
	case actSave:
		return a.saveForm(ctx, ev)
	case actOffCancel:
		a.update(ws, func(st *viewState) { st.Off = "" })
		return nil
	case actOffOK:
		return a.confirmOff(ctx, ev)
	case actAllow:
		return a.allowEvent(ctx, ev)
	}
	for _, action := range []string{actEdit, actToggle, actDelete, actReveal} {
		if id, ok := strings.CutPrefix(ev.NodeID, action+"/"); ok && ev.Action == action {
			return a.rowAction(ctx, ev, action, id)
		}
	}
	return nil
}

func (a *app) selectNode(ws string, ev pluginsdk.UIEvent) error {
	id := decodeString(ev)
	if event, ok := strings.CutPrefix(id, eventPrefix); ok && ev.Slot == sidebarSlot {
		a.update(ws, func(st *viewState) {
			if st.Event != event {
				st.Row = ""
			}
			st.Event, st.Form, st.Off, st.Notice = event, nil, "", ""
		})
		return nil
	}
	if ev.Slot == mainSlot && ev.NodeID == tableID {
		if _, ok := a.findRow(ws, id); ok {
			a.update(ws, func(st *viewState) { st.Row, st.Notice = id, "" })
		}
	}
	return nil
}

func (a *app) findRow(ws, id string) (Row, bool) {
	for _, ev := range a.cached(ws).Events {
		if i := slices.IndexFunc(ev.Hooks, func(r Row) bool { return r.ID == id }); i >= 0 {
			return ev.Hooks[i], true
		}
	}
	return Row{}, false
}

func (a *app) eventOf(ws, rowID string) (EventRow, bool) {
	for _, ev := range a.cached(ws).Events {
		if slices.ContainsFunc(ev.Hooks, func(r Row) bool { return r.ID == rowID }) {
			return ev, true
		}
	}
	return EventRow{}, false
}

func (a *app) openNew(ws string) error {
	reply := a.cached(ws)
	st := resolve(reply, a.state(ws))
	ev, ok := findEvent(reply, st.Event)
	if !ok {
		ev, ok = findEvent(reply, defaultEvent)
	}
	if !ok {
		return errNoRow
	}
	draft := newDraft(reply, ev)
	a.update(ws, func(st *viewState) { st.Form, st.Off, st.Event = draft, "", ev.ID })
	return nil
}

func (a *app) draft(ws string, ev pluginsdk.UIEvent) error {
	var values map[string]any
	if err := json.Unmarshal(ev.Value, &values); err != nil {
		return fmt.Errorf("%s value: %w", ev.Action, err)
	}
	var missing bool
	a.update(ws, func(st *viewState) {
		if st.Form == nil {
			missing = true
			return
		}
		st.Form.apply(values)
		st.Form.Err = ""
	})
	if missing {
		return errNoDraft
	}
	return nil
}

func (a *app) saveForm(ctx context.Context, ev pluginsdk.UIEvent) error {
	ws := ev.WorkspaceID
	st := a.state(ws)
	d := st.Form
	if d == nil {
		return errNoDraft
	}
	reply := a.cached(ws)
	args, err := d.saveArgsChecked(reply)
	if err != nil {
		a.update(ws, func(st *viewState) { st.Form.Err = sentence(err) })
		return nil
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	out, err := a.save(ctx, pluginsdk.CommandRun{ID: cmdSave, WorkspaceID: ws, Args: raw, Agent: ev.Agent, Caller: ev.Caller})
	if err != nil {
		a.update(ws, func(st *viewState) {
			if st.Form != nil {
				st.Form.Err = sentence(err)
			}
		})
		if ev.Agent || ev.Caller != "" {
			return err
		}
		return nil
	}
	reply2, _ := out.(saveReply)
	a.update(ws, func(st *viewState) {
		st.Form = nil
		st.Event = d.event()
		st.Row = reply2.ID
	})
	return nil
}

func (d *formDraft) saveArgsChecked(reply ListReply) (saveArgs, error) {
	if err := d.check(reply); err != nil {
		return saveArgs{}, err
	}
	return d.saveArgs(reply.Project)
}

func (a *app) rowAction(ctx context.Context, ev pluginsdk.UIEvent, action, id string) error {
	ws := ev.WorkspaceID
	row, ok := a.findRow(ws, id)
	if !ok {
		return errNoRow
	}
	switch action {
	case actEdit:
		return a.editRow(ws, row)
	case actToggle:
		if readOnly(row) {
			return nil
		}
		if claudehooks.Source(row.Source) == claudehooks.SourceProject && row.On {
			a.update(ws, func(st *viewState) { st.Off, st.Row = row.ID, row.ID })
			return nil
		}
		return a.toggleRow(ctx, ev, row)
	case actDelete:
		if readOnly(row) {
			return nil
		}
		return a.deleteRow(ctx, ev, row)
	case actReveal:
		return a.revealRow(ctx, row)
	}
	return nil
}

func (a *app) editRow(ws string, row Row) error {
	switch {
	case readOnly(row):
		return nil
	case !row.On && row.Kind != kindAction && row.Source != sourceMac:
		a.update(ws, func(st *viewState) { st.Notice = "Turn it on first." })
		return errTurnOnFirst
	case !row.Editable:
		a.update(ws, func(st *viewState) { st.Notice = "Edit it in the file." })
		return errNotEditable
	}
	ev, ok := a.eventOf(ws, row.ID)
	if !ok {
		return errNoRow
	}
	a.update(ws, func(st *viewState) { st.Form, st.Row, st.Notice = editDraft(ev, row), row.ID, "" })
	return nil
}

func (a *app) toggleRow(ctx context.Context, ev pluginsdk.UIEvent, row Row) error {
	raw, err := json.Marshal(idArgs{ID: row.ID, Project: a.cached(ev.WorkspaceID).Project})
	if err != nil {
		return err
	}
	out, err := a.toggle(ctx, pluginsdk.CommandRun{ID: cmdToggle, WorkspaceID: ev.WorkspaceID, Args: raw, Agent: ev.Agent, Caller: ev.Caller})
	if err != nil {
		return err
	}
	if reply, ok := out.(toggleReply); ok {
		a.update(ev.WorkspaceID, func(st *viewState) { st.Row = reply.ID })
	}
	return nil
}

func (a *app) confirmOff(ctx context.Context, ev pluginsdk.UIEvent) error {
	ws := ev.WorkspaceID
	st := a.state(ws)
	if st.Off == "" {
		return errOffSheet
	}
	row, ok := a.findRow(ws, st.Off)
	a.update(ws, func(st *viewState) { st.Off = "" })
	if !ok {
		return errNoRow
	}
	return a.toggleRow(ctx, ev, row)
}

func (a *app) deleteRow(ctx context.Context, ev pluginsdk.UIEvent, row Row) error {
	raw, err := json.Marshal(idArgs{ID: row.ID, Project: a.cached(ev.WorkspaceID).Project})
	if err != nil {
		return err
	}
	if _, err := a.remove(ctx, pluginsdk.CommandRun{ID: cmdDelete, WorkspaceID: ev.WorkspaceID, Args: raw, Agent: ev.Agent, Caller: ev.Caller}); err != nil {
		return err
	}
	a.update(ev.WorkspaceID, func(st *viewState) {
		if st.Row == row.ID {
			st.Row = ""
		}
	})
	return nil
}

func (a *app) revealRow(ctx context.Context, row Row) error {
	if row.Path == "" {
		return nil
	}
	return reveal(ctx, row.Path)
}

func (a *app) openRow(ctx context.Context, ev pluginsdk.UIEvent, id string) (any, error) {
	row, ok := a.findRow(ev.WorkspaceID, id)
	switch {
	case !ok:
		return nil, errNoRow
	case row.Path == "":
		return nil, nil
	}
	return editorcall.Open(ctx, a.h, ev, editorapi.OpenArgs{Path: row.Path, Focus: true})
}

func (a *app) allowEvent(ctx context.Context, ev pluginsdk.UIEvent) error {
	ws := ev.WorkspaceID
	reply := a.cached(ws)
	target := strings.TrimPrefix(ev.NodeID, actAllow+"/")
	args := allowArgs{}
	switch {
	case ev.NodeID == tableID:
		row, ok := a.findRow(ws, decodeString(ev))
		if !ok || !row.NeedsTrust {
			return nil
		}
		target = allowTarget(reply, row)
	case strings.HasPrefix(target, macIDPrefix), strings.HasPrefix(target, repoIDPrefix):
		row, ok := a.findRow(ws, target)
		if !ok {
			return errNoRow
		}
		target = allowTarget(reply, row)
	}
	switch {
	case strings.HasPrefix(target, "mac/"):
		args.Event = strings.TrimPrefix(target, "mac/")
	case strings.HasPrefix(target, "repo/"):
		args.Project = strings.TrimPrefix(target, "repo/")
	default:
		return nil
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	cmd := pluginsdk.CommandRun{ID: cmdAllow, WorkspaceID: ws, Args: raw, Agent: ev.Agent, Caller: ev.Caller}
	if err := userOnly(cmd); err != nil {
		return err
	}
	key := "allow:" + ws + ":" + target
	if !a.claim(key) {
		return nil
	}
	go func() {
		defer a.release(key)
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), allowWait)
		defer cancel()
		_, err := a.allow(ctx, cmd)
		logError("allow", err)
		logError("render", a.renderWorkspace(ctx, ws))
	}()
	return nil
}

func (a *app) newHook(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if err := userOnly(cmd); err != nil {
		return nil, err
	}
	ws := cmd.WorkspaceID
	if _, err := a.snapshot(ctx, ws, a.state(ws).Project); err != nil {
		return nil, err
	}
	if err := a.openNew(ws); err != nil {
		return nil, err
	}
	return nil, a.renderWorkspace(ctx, ws)
}
