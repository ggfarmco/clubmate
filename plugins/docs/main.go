package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/cardcall"
	"clubmate/plugins/internal/delta"
	"clubmate/plugins/internal/docsapi"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/fileindex"
)

const (
	changedTopic   = "docs.changed"
	openedTopic    = "docs.opened"
	shownTopic     = "docs.shown"
	docsID         = "docs"
	agentsPlugin   = "agents"
	factoryPlugin  = "factory"
	docGateCommand = cmdid.AgentsDocGate
	queuedNote     = "queued: shown when this turn is reviewed"
	unseenNote     = "queued: opens when the user selects your session"
)

var (
	errGatedArg = errors.New("invalid_params: only the agents plugin sets gated")
	errFromArg  = errors.New("invalid_params: only the Factory sets from, for a document that the user opens")
)

type docs struct {
	h       *pluginsdk.Host
	clock   clock
	uploads string
	factory string
	index   fileindex.Index
	mu      sync.Mutex
	spaces  map[string]*space
	revs    delta.Observed
	scoped  delta.Observed
	cards   cardcall.Cards
}

type openArgs struct {
	Path    string `json:"path"`
	Session string `json:"session"`
	Gated   *bool  `json:"gated"`
	From    string `json:"from"`
}

type presentArgs struct {
	Path    string `json:"path"`
	Title   string `json:"title"`
	Session string `json:"session"`
	Gated   *bool  `json:"gated"`
}

type docGateResult struct {
	Queued bool `json:"queued"`
	Unseen bool `json:"unseen"`
}

type readArgs struct {
	Path string `json:"path"`
}

type openResult struct {
	Path string `json:"path"`
	Note string `json:"note,omitempty"`
}

type readResult struct {
	Path  string `json:"path"`
	Title string `json:"title"`
	HTML  string `json:"html"`
	Rev   int    `json:"rev"`
	Kind  string `json:"kind"`
}

type changedEvent struct {
	Workspace string `json:"workspace"`
	Path      string `json:"path"`
	Rev       int    `json:"rev"`
}

type shownEvent struct {
	Workspace string `json:"workspace"`
	Path      string `json:"path"`
}

type openedEvent struct {
	Workspace string `json:"workspace"`
	Session   string `json:"session"`
	Path      string `json:"path"`
}

func newDocs(c clock, uploads string) *docs {
	return &docs{clock: c, uploads: uploads, index: fileindex.New(), spaces: map[string]*space{}}
}

func main() {
	var uploads string
	if dir := pluginsdk.StateDir(); dir != "" {
		uploads = filepath.Join(filepath.Dir(dir), "agents", "uploads")
	}
	d := newDocs(realClock{}, uploads)
	if uploads != "" {
		d.factory = filepath.Join(filepath.Dir(pluginsdk.StateDir()), factoryPlugin)
	}
	pluginsdk.Main(pluginsdk.Plugin{Init: d.init, Command: d.command, UIEvent: d.uiEvent, BusEvent: d.busEvent, FSChanged: d.fsChanged})
}

func (d *docs) init(ctx context.Context, h *pluginsdk.Host) error {
	d.h, d.cards.Host = h, h
	d.revs.Store = h
	ready, err := h.Publish(ctx, h.PluginID()+".ready", nil)
	if err != nil {
		return err
	}
	for _, topic := range append([]string{contract.TopicWorkspaceDeleted}, factoryapi.RefTopics...) {
		if _, err := h.Subscribe(ctx, topic, ready.Seq); err != nil {
			return err
		}
	}
	return nil
}

func (d *docs) command(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	switch cmd.ID {
	case "docs.open":
		var args openArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return d.open(ctx, h, cmd, args)
	case "docs.present":
		var args presentArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return d.present(ctx, h, cmd, args)
	case "docs.read":
		var args readArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return d.read(ctx, h, cmd.WorkspaceID, args.Path)
	case cmdid.DocsNames:
		return d.namesCmd(ctx, h, cmd.WorkspaceID)
	case "docs.list":
		var args listArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return d.listCmd(ctx, h, cmd.WorkspaceID, args)
	case "docs.close":
		return nil, d.close(ctx, h, cmd.WorkspaceID)
	}
	return nil, fmt.Errorf("unknown command %q", cmd.ID)
}

func (d *docs) busEvent(ctx context.Context, h *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	if ev.Topic != contract.TopicWorkspaceDeleted {
		d.cardsEvent(ctx, h, ev)
		return
	}
	var p contract.WorkspaceDeleted
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		logError(ev.Topic, err)
		return
	}
	d.cards.Forget(p.Workspace)
	logError("forget docs "+p.Workspace, d.revs.Forget(ctx, docsTracker(p.Workspace)))
	d.mu.Lock()
	s := d.spaces[p.Workspace]
	delete(d.spaces, p.Workspace)
	d.mu.Unlock()
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	logError("unwatch "+p.Workspace, d.unwatch(ctx, h, s))
}

func (d *docs) open(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun, args openArgs) (any, error) {
	ws, err := h.GetWorkspace(ctx, cmd.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if args.Gated != nil && cmd.Via != agentsPlugin {
		return nil, errGatedArg
	}
	session := cmp.Or(args.Session, cmd.Caller)
	sessions := lazySessions(ctx, h, ws.ID)
	path, anchor := splitAnchor(args.Path)
	root := ""
	if args.From != "" {
		if cmd.Via != factoryPlugin || cmd.Agent || cmd.Caller != "" {
			return nil, errFromArg
		}
		if root = d.sharedBoard(path); root == "" {
			return nil, errNotInWorkspace
		}
	} else {
		path = d.absolute(ws, sessions, session, path)
	}
	allow := d.scopeIn(ctx, ws, sessions, root)
	abs, src, err := load(path, allow)
	if err != nil {
		return nil, err
	}
	if cmd.Viewer != "" {
		return openResult{Path: abs}, nil
	}
	if note := d.queued(ctx, h, cmd, docsapi.GateArgs{Session: cmd.Caller, For: session, Path: withAnchor(abs, anchor), Mode: "open"}); note != "" {
		return openResult{Path: abs, Note: note}, nil
	}
	s := d.space(ws.ID)
	s.mu.Lock()
	s.stack, s.root, s.from = []entry{{path: abs, anchor: anchor}}, root, args.From
	s.prune()
	err = d.ensureWatch(ctx, h, ws.ID, s)
	if err == nil {
		err = show(ctx, h, ws.ID, s.viewOf(src, nil, allow, d.cardsFor(h, ws.ID, root)))
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	logError("focus "+ws.ID, h.Focus(ctx, ws.ID, docsID, popupSlot))
	if cmd.Agent || args.Gated != nil {
		_, err := h.Publish(ctx, openedTopic, openedEvent{Workspace: ws.ID, Session: session, Path: abs})
		logError("publish "+openedTopic, err)
	}
	if root == "" && !cmd.Agent && cmd.Caller == "" && args.Gated == nil {
		d.shown(ctx, h, ws.ID, abs)
	}
	return openResult{Path: abs}, nil
}

func (d *docs) shown(ctx context.Context, h *pluginsdk.Host, workspaceID, path string) {
	_, err := h.Publish(ctx, shownTopic, shownEvent{Workspace: workspaceID, Path: path})
	logError("publish "+shownTopic, err)
}

func (d *docs) present(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun, args presentArgs) (any, error) {
	ws, err := h.GetWorkspace(ctx, cmd.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if args.Gated != nil && cmd.Via != agentsPlugin {
		return nil, errGatedArg
	}
	session := cmp.Or(args.Session, cmd.Caller)
	path, _ := splitAnchor(args.Path)
	sessions := lazySessions(ctx, h, ws.ID)
	abs, _, err := load(d.absolute(ws, sessions, session, path), d.scope(ctx, ws, sessions))
	if err != nil {
		return nil, err
	}
	if note := d.queued(ctx, h, cmd, docsapi.GateArgs{Session: cmd.Caller, For: session, Path: abs, Mode: "present", Title: args.Title}); note != "" {
		return openResult{Path: abs, Note: note}, nil
	}
	if _, err := h.Publish(ctx, docsapi.TopicPresented, docsapi.Presented{Workspace: ws.ID, Session: session, Path: abs, Title: args.Title}); err != nil {
		return nil, err
	}
	return openResult{Path: abs}, nil
}

func (d *docs) queued(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun, args docsapi.GateArgs) string {
	if !cmd.Agent || args.Session == "" {
		return ""
	}
	var res docGateResult
	if err := h.RunCommand(ctx, docGateCommand, cmd.WorkspaceID, args, &res); err != nil {
		logError("ask the doc gate", err)
		return ""
	}
	switch {
	case res.Unseen:
		return unseenNote
	case res.Queued:
		return queuedNote
	}
	return ""
}

func (d *docs) read(ctx context.Context, h *pluginsdk.Host, workspaceID, path string) (any, error) {
	ws, err := h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	sessions := lazySessions(ctx, h, ws.ID)
	allow := d.scope(ctx, ws, sessions)
	abs, src, err := load(d.absolute(ws, sessions, "", path), allow)
	if err != nil {
		return nil, err
	}
	doc, kind := render(src, abs, allow, d.cards.Read(ctx, ws.ID))
	s := d.space(ws.ID)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.read(abs)
	st := s.track(abs)
	st.seen(src)
	if err := d.ensureWatch(ctx, h, ws.ID, s); err != nil {
		return nil, err
	}
	return readResult{Path: abs, Title: doc.Title, HTML: doc.HTML, Rev: st.rev, Kind: kind}, nil
}

func (d *docs) absolute(ws contract.Workspace, sessions sessionsFn, session, path string) string {
	return d.landed(ws, sessions, d.joined(ws, sessions, session, path))
}

func (d *docs) joined(ws contract.Workspace, sessions sessionsFn, session, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	if session != "" {
		if list, err := sessions(); err == nil {
			if s, ok := agentcall.Find(list, session); ok && s.Worktree != "" {
				return filepath.Join(s.Worktree, path)
			}
		}
	}
	if len(ws.Folders) == 0 {
		return path
	}
	return filepath.Join(ws.Folders[0].Path, path)
}

func (d *docs) space(workspaceID string) *space {
	d.mu.Lock()
	defer d.mu.Unlock()
	s, ok := d.spaces[workspaceID]
	if !ok {
		s = &space{docs: map[string]*docState{}, pending: map[string]bool{}}
		d.spaces[workspaceID] = s
	}
	return s
}

func (d *docs) lookup(workspaceID string) *space {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.spaces[workspaceID]
}

func eventPath(ev pluginsdk.UIEvent) (string, error) {
	var path string
	if err := json.Unmarshal(ev.Value, &path); err != nil {
		return "", fmt.Errorf("%s value: %w", ev.Action, err)
	}
	return path, nil
}

func logError(what string, err error) {
	pluginsdk.LogError("docs", what, err)
}
