package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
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
	nvimPlugin     = "editor-nvim"
	docGateCommand = cmdid.AgentsDocGate
	queuedNote     = "queued: shown when this turn is reviewed"
	unseenNote     = "offered: the user can open the document from the chat or Materials"
	heldOfferNote  = "queued: after release the user can open the document from the chat or Materials"
	closedNote     = "not shown: no open Clubmate app is there to show it"
)

var (
	errGatedArg = errors.New("invalid_params: only the agents plugin sets gated")
	errNoClient = errors.New("Clubmate is not open here, so the document was not shown")
	errFromArg  = errors.New("invalid_params: only the Factory sets from, for a document that the user opens")
)

type docs struct {
	h       *pluginsdk.Host
	key     []byte
	keyRead chan struct{}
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

func newDocs(uploads string) *docs {
	return &docs{uploads: uploads, index: fileindex.New(), spaces: map[string]*space{}, keyRead: make(chan struct{})}
}

func main() {
	var uploads string
	if dir := pluginsdk.StateDir(); dir != "" {
		uploads = filepath.Join(filepath.Dir(dir), "agents", "uploads")
	}
	d := newDocs(uploads)
	if uploads != "" {
		d.factory = filepath.Join(filepath.Dir(pluginsdk.StateDir()), factoryPlugin)
	}
	pluginsdk.Main(pluginsdk.Plugin{Init: d.init, Command: d.command, BusEvent: d.busEvent, FSChanged: d.fsChanged})
}

func (d *docs) init(ctx context.Context, h *pluginsdk.Host) error {
	d.h, d.cards.Host = h, h
	d.revs.Store = h
	d.addScreens(h)
	if err := d.loadGrantKey(ctx, h); err != nil {
		return err
	}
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
	}
	return nil, fmt.Errorf("unknown command %q", cmd.ID)
}

func (d *docs) busEvent(ctx context.Context, _ *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	if ev.Topic != contract.TopicWorkspaceDeleted {
		d.cardsEvent(ctx, ev)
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
	logError("unwatch "+p.Workspace, d.unwatch(ctx, s))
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
		if err := d.waitGrantKey(ctx); err != nil {
			return nil, err
		}
	} else {
		path = d.absolute(ws, sessions, session, path)
	}
	allow := within(root)
	if root == "" {
		allow = d.scope(ctx, ws, sessions)
	}
	abs, _, err := load(path, allow)
	if err != nil {
		return nil, err
	}
	if note := d.queued(ctx, h, cmd, docsapi.GateArgs{Session: cmd.Caller, For: session, Path: withAnchor(abs, anchor), Mode: "open"}); note != "" {
		return docsapi.OpenReply{Path: abs, Note: note}, nil
	}
	// A missing session or a failed gate check must never move a local window.
	if cmd.Agent {
		return nil, errors.New("could not confirm the document offer in the agent session")
	}
	to := contract.ClientOpenParams{Place: contract.Place{Workspace: ws.ID, Route: routeDoc, Params: d.place(ws.ID, abs, anchor, args.From)}, Target: openTarget(ctx, cmd, args)}
	shown, err := h.OpenPlace(ctx, to)
	if err != nil {
		return nil, err
	}
	out := docsapi.OpenReply{Path: abs, Delivered: &shown.Delivered}
	if !shown.Delivered {
		if !slices.Contains([]string{"", pluginsdk.ViaCore, pluginsdk.ViaRemote, agentsPlugin}, cmd.Via) {
			return nil, errNoClient
		}
		out.Note = closedNote
		return out, nil
	}
	if args.Gated != nil {
		_, err := h.Publish(ctx, openedTopic, openedEvent{Workspace: ws.ID, Session: session, Path: abs})
		logError("publish "+openedTopic, err)
	}
	if root == "" && cmd.Caller == "" && args.Gated == nil && !cmd.By.RemoteApp() {
		d.shown(ctx, h, ws.ID, abs)
	}
	return out, nil
}

func openTarget(ctx context.Context, cmd pluginsdk.CommandRun, args openArgs) string {
	by, _ := pluginsdk.SubjectFrom(ctx)
	if by.Kind == contract.KindApp && !cmd.Agent && args.Gated == nil && cmd.Via != nvimPlugin {
		return ""
	}
	return contract.TargetLocal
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
		return docsapi.OpenReply{Path: abs, Note: note}, nil
	}
	if _, err := h.Publish(ctx, docsapi.TopicPresented, docsapi.Presented{Workspace: ws.ID, Session: session, Path: abs, Title: args.Title}); err != nil {
		return nil, err
	}
	return docsapi.OpenReply{Path: abs}, nil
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
	case res.Queued && args.Mode == "open":
		return heldOfferNote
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
	doc, kind := render(src, abs, allow, d.cards.Read(ctx, ws.ID), nil, nil)
	rev, err := d.reads(ctx, ws.ID, abs, src)
	if err != nil {
		return nil, err
	}
	return readResult{Path: abs, Title: doc.Title, HTML: doc.HTML, Rev: rev, Kind: kind}, nil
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

func logError(what string, err error) {
	pluginsdk.LogError("docs", what, err)
}
