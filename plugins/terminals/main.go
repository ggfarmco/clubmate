package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/coalesce"
)

const (
	sectionID    = "terminals"
	titlePrefix  = "Terminal "
	refreshEvery = 2 * time.Second
	offerLabel   = "Show the terminal “%s”"
	offerDetail  = "started by this agent · into the split"
)

var (
	errUnknownAction = errors.New("unknown action")
	errUserOnly      = errors.New("command is user-only")
	errEmptyTitle    = errors.New("empty title")
	errOnceCommand   = errors.New("once needs command")
	errEditorCommand = errors.New("editor needs command")
	errNoTerminal    = errors.New("invalid_params: name the terminal by its id")
)

type closeArgs struct {
	SessionID string `json:"sessionId"`
}

type newArgs struct {
	Cwd     string   `json:"cwd"`
	Command []string `json:"command"`
	Title   string   `json:"title"`
	Quiet   bool     `json:"quiet"`
	Root    string   `json:"root"`
	Once    bool     `json:"once"`
	Editor  bool     `json:"editor"`
}

type newResult struct {
	Session string `json:"session"`
	Offered bool   `json:"offered,omitempty"`
	ID      string `json:"id"`
}

type app struct {
	mu        sync.Mutex
	known     map[string]string
	seen      map[string]time.Time
	records   map[string]record
	published map[string][]contract.TerminalInstance
	clock     int64
	linked    coalesce.Lists[string, editorLink]
	asking    map[string]asks

	viewMu sync.Mutex
	views  map[string][]terminal
}

func main() {
	a := &app{known: map[string]string{}, seen: map[string]time.Time{}, records: map[string]record{},
		published: map[string][]contract.TerminalInstance{}, views: map[string][]terminal{}, asking: map[string]asks{}}
	pluginsdk.Main(pluginsdk.Plugin{Init: a.init, Command: a.command, BusEvent: a.busEvent})
}

func (a *app) init(ctx context.Context, h *pluginsdk.Host) error {
	a.addRoutes(h)
	if err := h.StorageDeletePrefix(ctx, "selected/"); err != nil {
		return err
	}
	ready, err := h.Publish(ctx, "terminals.ready", nil)
	if err != nil {
		return err
	}
	workspaces, err := h.ListWorkspaces(ctx)
	if err != nil {
		return err
	}
	for _, p := range workspaces {
		pluginsdk.LogError(sectionID, "take over the old editors", a.takeOver(ctx, h, p))
		err := a.change(ctx, h, p.ID, func() error {
			_, err := a.closeEnded(ctx, h, p.ID)
			pluginsdk.LogError("terminals", "close ended", err)
			return nil
		})
		if err != nil {
			return err
		}
	}
	if _, err := h.Subscribe(ctx, "workspace.*", ready.Seq); err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, "session.*", ready.Seq); err != nil {
		return err
	}
	for _, topic := range []string{contract.TopicActivities, cmdid.EditorsLinked} {
		if _, err := h.Subscribe(ctx, topic, ready.Seq); err != nil {
			return err
		}
	}
	go pluginsdk.Every(ctx, refreshEvery, func() { a.refresh(ctx, h) })
	return nil
}

func (a *app) refresh(ctx context.Context, h *pluginsdk.Host) {
	for _, workspaceID := range a.polled() {
		if err := a.change(ctx, h, workspaceID, func() error { return nil }); err != nil && ctx.Err() == nil {
			fmt.Fprintln(os.Stderr, "terminals: refresh:", err)
		}
	}
}

func (a *app) polled() []string {
	a.viewMu.Lock()
	defer a.viewMu.Unlock()
	var ids []string
	for workspaceID, list := range a.views {
		if slices.ContainsFunc(list, func(t terminal) bool { return t.State == contract.SessionStateRunning }) {
			ids = append(ids, workspaceID)
		}
	}
	return ids
}

func (a *app) command(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	if cmd.ID == "terminals.busy" {
		return a.busyCommand(ctx, h, cmd)
	}
	switch cmd.ID {
	case "terminals.new":
		return a.newCommand(ctx, h, cmd)
	case cmdid.TerminalsRename, cmdid.TerminalsRestart:
		return nil, a.userCommand(ctx, h, cmd)
	case instancesTopic:
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.listInstances(ctx, h, cmd.WorkspaceID)
	case cmdid.TerminalsClose:
		return nil, a.closeCommand(ctx, h, cmd)
	}
	return nil, fmt.Errorf("%w: command %q", errUnknownAction, cmd.ID)
}

func (a *app) closeCommand(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun) error {
	var args closeArgs
	if err := json.Unmarshal(cmd.Args, &args); err != nil {
		return fmt.Errorf("terminals.close args: %w", err)
	}
	if args.SessionID == "" {
		return errNoTerminal
	}
	if cmd.Agent || cmd.Caller != "" {
		asked, title, err := a.askClose(ctx, h, cmd.WorkspaceID, args.SessionID, forClose)
		if err != nil {
			return err
		}
		if err := agentRefusal(title, asked); err != nil {
			return err
		}
	}
	return a.close(ctx, h, cmd.WorkspaceID, args.SessionID)
}

func (a *app) newCommand(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	var args newArgs
	if len(cmd.Args) > 0 {
		if err := json.Unmarshal(cmd.Args, &args); err != nil {
			return nil, fmt.Errorf("terminals.new args: %w", err)
		}
	}
	agent := cmd.Agent || cmd.Caller != ""
	if len(args.Command) > 0 && agent {
		return nil, fmt.Errorf("%w: terminals.new with command", errUserOnly)
	}
	if args.Once && len(args.Command) == 0 {
		return nil, errOnceCommand
	}
	if args.Editor && len(args.Command) == 0 {
		return nil, errEditorCommand
	}
	quiet := agent || args.Quiet
	own := userOwner()
	if agent || args.Quiet && len(args.Command) == 0 {
		own = owner{opener: cmd.Caller}
	}
	created, title, err := a.add(ctx, h, cmd.WorkspaceID, args, !quiet, own)
	if err != nil {
		return nil, err
	}
	if !quiet {
		_, err := h.OpenPlace(ctx, contract.ClientOpenParams{Place: contract.Place{Workspace: cmd.WorkspaceID, Route: routeTerminal, Params: sdui.Params{paramID: created.ID}}})
		if err != nil {
			return nil, fmt.Errorf("terminal %s runs, but it was not shown: %w", created.ID, err)
		}
		return created, nil
	}
	if cmd.Caller == "" {
		return created, nil
	}
	err = h.RunCommand(ctx, contract.CommandAgentsOffer, cmd.WorkspaceID, contract.OfferRequest{
		Session: cmd.Caller, Tool: contract.OfferTerminal, Label: fmt.Sprintf(offerLabel, title), Detail: offerDetail, Args: contract.OfferArgs{Terminal: created.ID},
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("terminal %s runs, but its offer failed: %w", created.ID, err)
	}
	created.Offered = true
	return created, nil
}

func (a *app) add(ctx context.Context, h *pluginsdk.Host, workspaceID string, args newArgs, show bool, own owner) (created newResult, title string, err error) {
	env := own.env(ctx, h, workspaceID)
	err = a.change(ctx, h, workspaceID, func() (err error) {
		created, title, err = a.create(ctx, h, workspaceID, args, show, own, env)
		return err
	})
	return created, title, err
}

func (a *app) busEvent(ctx context.Context, h *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	switch ev.Topic {
	case contract.TopicActivities:
		a.waitingChanged(ctx, h, ev)
		return
	case cmdid.EditorsLinked:
		a.linkedChanged(ctx, h)
		return
	}
	a.mu.Lock()
	workspaceID, err := a.eventWorkspace(ev)
	a.mu.Unlock()
	if err != nil {
		fmt.Fprintln(os.Stderr, "terminals:", ev.Topic, err)
		return
	}
	if workspaceID == "" {
		return
	}
	err = a.change(ctx, h, workspaceID, func() error {
		switch ev.Topic {
		case contract.TopicSessionRemoved:
			var gone contract.SessionGone
			if err := json.Unmarshal(ev.Payload, &gone); err != nil {
				return err
			}
			pluginsdk.LogError("terminals", "forget", a.dropRecord(ctx, h, gone.ID))
		case contract.TopicSessionExited:
			a.leaveEnded(ctx, h, workspaceID)
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "terminals:", ev.Topic, err)
	}
}

func (a *app) leaveEnded(ctx context.Context, h *pluginsdk.Host, workspaceID string) {
	closed, err := a.closeEnded(ctx, h, workspaceID)
	if err != nil {
		fmt.Fprintln(os.Stderr, "terminals: close ended:", err)
	}
	for _, activity := range closed {
		if _, err := h.Publish(ctx, closedTopic, contract.TerminalClosed{Workspace: workspaceID, Activity: activity}); err != nil {
			fmt.Fprintln(os.Stderr, "terminals: closed:", err)
		}
	}
}

func (a *app) eventWorkspace(ev pluginsdk.Event) (string, error) {
	switch ev.Topic {
	case contract.TopicWorkspaceCreated:
		var created contract.WorkspaceChanged
		err := json.Unmarshal(ev.Payload, &created)
		return created.Workspace, err
	case contract.TopicWorkspaceDeleted:
		var deleted contract.WorkspaceDeleted
		err := json.Unmarshal(ev.Payload, &deleted)
		delete(a.published, deleted.Workspace)
		delete(a.asking, deleted.Workspace)
		a.viewMu.Lock()
		delete(a.views, deleted.Workspace)
		a.viewMu.Unlock()
		return "", err
	case contract.TopicSessionExited:
		var exited contract.SessionExited
		if err := json.Unmarshal(ev.Payload, &exited); err != nil {
			return "", err
		}
		if exited.Owner != "terminals" {
			return "", nil
		}
		return exited.Workspace, nil
	case contract.TopicSessionKilled, contract.TopicSessionRemoved:
		var gone contract.SessionGone
		err := json.Unmarshal(ev.Payload, &gone)
		return a.known[gone.ID], err
	}
	return "", nil
}

func (a *app) create(ctx context.Context, h *pluginsdk.Host, workspaceID string, args newArgs, show bool, own owner, env []string) (newResult, string, error) {
	title := args.Title
	if title == "" {
		var err error
		if title, err = a.nextTitle(ctx, h, workspaceID); err != nil {
			return newResult{}, "", err
		}
	}
	w, err := h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return newResult{}, "", err
	}
	s, err := a.spawn(ctx, h, workspaceID, title, cmp.Or(args.Cwd, args.Root), args.Command, env, args.Editor)
	if err != nil {
		return newResult{}, "", err
	}
	r := record{ID: s.ID, Root: rootOf(w.Paths(), s.Cwd), ByAgent: own.byAgent(), Caller: own.caller, Opener: own.opener, Once: args.Once, Editor: args.Editor}
	if args.Editor && args.Root != "" {
		r.Root = args.Root
	}
	if show {
		r.LastUsed = a.stamp()
	}
	if err := a.saveRecord(ctx, h, s.ID, r); err != nil {
		return newResult{}, "", err
	}
	return newResult{Session: s.ID, ID: r.ID}, title, nil
}

func (a *app) restart(ctx context.Context, h *pluginsdk.Host, workspaceID, id string, endedOnly bool) error {
	if id == "" {
		return errNoTerminal
	}
	a.mu.Lock()
	_, r, ok, err := a.find(ctx, h, workspaceID, id)
	a.mu.Unlock()
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: %q", errUnknownTerminal, id)
	}
	own := r.owner()
	env := own.env(ctx, h, workspaceID)
	return a.change(ctx, h, workspaceID, func() error {
		was, r, ok, err := a.find(ctx, h, workspaceID, r.ID)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: %q", errUnknownTerminal, id)
		}
		if endedOnly && was.State == contract.SessionStateRunning {
			return nil
		}
		if r.Editor || old(was) {
			// A restart opens a shell, which does not keep the name of the editor.
			if was.Title, err = a.nextTitle(ctx, h, workspaceID); err != nil {
				return err
			}
			r.Title = ""
		}
		r.Caller, r.Opener, r.Once, r.Editor = own.caller, own.opener, false, false
		return a.replace(ctx, h, workspaceID, was, r, env)
	})
}

func (a *app) replace(ctx context.Context, h *pluginsdk.Host, workspaceID string, was pluginsdk.Session, r record, env []string) error {
	s, err := a.spawn(ctx, h, workspaceID, was.Title, was.Cwd, nil, env, false)
	if err != nil {
		return err
	}
	if err := a.saveRecord(ctx, h, s.ID, r); err != nil {
		return err
	}
	return a.removeSession(ctx, h, was)
}

func (a *app) close(ctx context.Context, h *pluginsdk.Host, workspaceID, id string) error {
	if id == "" {
		return errNoTerminal
	}
	return a.change(ctx, h, workspaceID, func() error {
		session, err := a.sessionOf(ctx, h, workspaceID, id)
		if err != nil {
			return err
		}
		return a.closeSession(ctx, h, workspaceID, session)
	})
}

func (a *app) closeSession(ctx context.Context, h *pluginsdk.Host, workspaceID, id string) error {
	sessions, err := ownSessions(ctx, h, workspaceID)
	if err != nil {
		return err
	}
	idx := slices.IndexFunc(sessions, func(s pluginsdk.Session) bool { return s.ID == id })
	if idx < 0 {
		return nil
	}
	return a.removeSession(ctx, h, sessions[idx])
}

func (a *app) removeSession(ctx context.Context, h *pluginsdk.Host, s pluginsdk.Session) error {
	if s.State == contract.SessionStateRunning {
		if err := h.KillSession(ctx, s.ID); err != nil {
			return err
		}
	}
	if err := h.RemoveSession(ctx, s.ID); err != nil {
		return err
	}
	delete(a.seen, s.ID)
	if err := a.dropRecord(ctx, h, s.ID); err != nil {
		return err
	}
	return h.StorageDelete(ctx, bellKey(s.ID))
}

func (a *app) spawn(ctx context.Context, h *pluginsdk.Host, workspaceID, title, cwd string, command, env []string, editor bool) (pluginsdk.Session, error) {
	req := pluginsdk.SessionRequest{WorkspaceID: workspaceID, Title: title, Cwd: cwd, Command: command, Env: slices.Concat(env, nvimEnv())}
	if editor {
		req.Env, req.UnsetEnv = append(req.Env, editorEnv()...), scrubEnv
	}
	if tools := pluginsdk.ToolsDir(); tools != "" {
		req.PathAppend = []string{tools}
	}
	s, err := h.CreateSession(ctx, req)
	if err != nil {
		return pluginsdk.Session{}, err
	}
	a.known[s.ID] = workspaceID
	return s, nil
}

func (a *app) change(ctx context.Context, h *pluginsdk.Host, workspaceID string, act func() error) error {
	if err := a.changeLocked(ctx, h, workspaceID, act); err != nil {
		return err
	}
	return a.redraw(ctx, h, workspaceID)
}

func (a *app) changeLocked(ctx context.Context, h *pluginsdk.Host, workspaceID string, act func() error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := act(); err != nil {
		return err
	}
	_, err := a.load(ctx, h, workspaceID)
	return err
}

func (a *app) redraw(ctx context.Context, h *pluginsdk.Host, workspaceID string) error {
	return errors.Join(h.Invalidate(ctx, workspaceID, routeList, nil), h.Invalidate(ctx, workspaceID, routeTerminal, nil))
}

func (a *app) load(ctx context.Context, h *pluginsdk.Host, workspaceID string) ([]terminal, error) {
	sessions, err := ownSessions(ctx, h, workspaceID)
	if err != nil {
		return nil, err
	}
	list := make([]terminal, 0, len(sessions))
	for _, s := range sessions {
		a.known[s.ID] = workspaceID
		r, err := a.record(ctx, h, workspaceID, s)
		if err != nil {
			return nil, err
		}
		t := r.row(h.PluginID(), s, a.asking[workspaceID].roots)
		if s.BellAt != nil {
			t.BellAt = s.BellAt.UnixMicro()
		}
		if t.Bell, err = a.unseenBell(ctx, h, s); err != nil {
			return nil, err
		}
		list = append(list, t)
	}
	if err := a.publish(ctx, h, workspaceID, sessions); err != nil {
		return nil, err
	}
	a.viewMu.Lock()
	defer a.viewMu.Unlock()
	a.views[workspaceID] = list
	return list, nil
}

func (a *app) terminals(ctx context.Context, h *pluginsdk.Host, workspaceID string) ([]terminal, error) {
	a.viewMu.Lock()
	list, ok := a.views[workspaceID]
	a.viewMu.Unlock()
	if ok {
		return list, nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.load(ctx, h, workspaceID)
}

func (a *app) unseenBell(ctx context.Context, h *pluginsdk.Host, s pluginsdk.Session) (bool, error) {
	if s.BellAt == nil {
		return false, nil
	}
	seen, ok := a.seen[s.ID]
	if !ok {
		if _, err := h.StorageGet(ctx, bellKey(s.ID), &seen); err != nil {
			return false, err
		}
		a.seen[s.ID] = seen
	}
	return s.BellAt.After(seen), nil
}

func (a *app) looked(ctx context.Context, h *pluginsdk.Host, workspaceID, id string, bell int64) error {
	return a.change(ctx, h, workspaceID, func() error {
		s, r, ok, err := a.find(ctx, h, workspaceID, id)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: %q", errUnknownTerminal, id)
		}
		if s.BellAt != nil && s.BellAt.UnixMicro() <= bell {
			if err := h.StorageSet(ctx, bellKey(s.ID), *s.BellAt); err != nil {
				return err
			}
			a.seen[s.ID] = *s.BellAt
		}
		r.LastUsed = a.stamp()
		return a.saveRecord(ctx, h, s.ID, r)
	})
}

func (a *app) nextTitle(ctx context.Context, h *pluginsdk.Host, workspaceID string) (string, error) {
	sessions, err := ownSessions(ctx, h, workspaceID)
	if err != nil {
		return "", err
	}
	return titlePrefix + strconv.Itoa(maxNumber(sessions)+1), nil
}

func maxNumber(sessions []pluginsdk.Session) int {
	highest := 0
	for _, s := range sessions {
		num, ok := strings.CutPrefix(s.Title, titlePrefix)
		if !ok {
			continue
		}
		n, err := strconv.Atoi(num)
		if err == nil && n > highest {
			highest = n
		}
	}
	return highest
}

func bellKey(sessionID string) string {
	return "bellSeen/" + sessionID
}
