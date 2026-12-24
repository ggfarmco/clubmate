package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	sidebarSlot  = "terminals.sidebar"
	mainSlot     = "terminals.main"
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
}

type newResult struct {
	Session string `json:"session"`
	Offered bool   `json:"offered,omitempty"`
	ID      string `json:"id"`
}

type busyResult struct {
	Busy    bool   `json:"busy"`
	Process string `json:"process"`
}

type app struct {
	mu        sync.Mutex
	known     map[string]string
	seen      map[string]time.Time
	rendered  map[string]views
	records   map[string]record
	published map[string][]contract.TerminalInstance
	front     map[string]map[string]bool
	clock     int64
}

type views struct {
	sidebar sdui.Node
	main    sdui.Node
	running bool
}

func main() {
	a := &app{known: map[string]string{}, seen: map[string]time.Time{}, rendered: map[string]views{},
		records: map[string]record{}, published: map[string][]contract.TerminalInstance{}, front: map[string]map[string]bool{}}
	pluginsdk.Main(pluginsdk.Plugin{Init: a.init, UIEvent: a.uiEvent, Command: a.command, BusEvent: a.busEvent})
}

func (a *app) init(ctx context.Context, h *pluginsdk.Host) error {
	ready, err := h.Publish(ctx, "terminals.ready", nil)
	if err != nil {
		return err
	}
	workspaces, err := h.ListWorkspaces(ctx)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, p := range workspaces {
		if _, err := a.closeEnded(ctx, h, p.ID); err != nil {
			fmt.Fprintln(os.Stderr, "terminals: close ended:", err)
		}
		if err := a.render(ctx, h, p.ID); err != nil {
			return err
		}
	}
	if _, err := h.Subscribe(ctx, "workspace.*", ready.Seq); err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, "session.*", ready.Seq); err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, contract.TopicUIScreen, ready.Seq); err != nil {
		return err
	}
	go pluginsdk.Every(ctx, refreshEvery, func() { a.refresh(ctx, h) })
	return nil
}

func (a *app) refresh(ctx context.Context, h *pluginsdk.Host) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, workspaceID := range a.polled() {
		if err := a.renderChanged(ctx, h, workspaceID, true); err != nil && ctx.Err() == nil {
			fmt.Fprintln(os.Stderr, "terminals: refresh:", err)
		}
	}
}

func (a *app) polled() []string {
	var ids []string
	for workspaceID, v := range a.rendered {
		if v.running {
			ids = append(ids, workspaceID)
		}
	}
	return ids
}

func (a *app) uiEvent(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) (any, error) {
	if ev.Agent || ev.Caller != "" {
		return nil, fmt.Errorf("%w: ui event %s", errUserOnly, ev.Action)
	}
	switch ev.Action {
	case "new":
		if _, _, err := a.add(ctx, h, ev.WorkspaceID, newArgs{}, true, userOwner()); err != nil {
			return nil, err
		}
		return nil, h.Focus(ctx, ev.WorkspaceID, sectionID, mainSlot)
	case "restart":
		return nil, a.restartSelected(ctx, h, ev.WorkspaceID)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.act(ctx, h, ev); err != nil {
		return nil, err
	}
	return nil, a.render(ctx, h, ev.WorkspaceID)
}

func (a *app) command(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	if cmd.ID == "terminals.busy" {
		var args closeArgs
		if err := json.Unmarshal(cmd.Args, &args); err != nil {
			return nil, fmt.Errorf("terminals.busy args: %w", err)
		}
		a.mu.Lock()
		id, err := a.sessionOf(ctx, h, cmd.WorkspaceID, args.SessionID)
		a.mu.Unlock()
		if err != nil {
			return nil, err
		}
		return busy(ctx, h, cmd.WorkspaceID, id)
	}
	switch cmd.ID {
	case "terminals.new":
		return a.newCommand(ctx, h, cmd)
	case cmdid.TerminalsRename, cmdid.TerminalsRestart:
		return nil, a.userCommand(ctx, h, cmd)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	switch cmd.ID {
	case instancesTopic:
		return a.listInstances(ctx, h, cmd.WorkspaceID)
	case "terminals.close":
		var args closeArgs
		if err := json.Unmarshal(cmd.Args, &args); err != nil {
			return nil, fmt.Errorf("terminals.close args: %w", err)
		}
		id, err := a.sessionOf(ctx, h, cmd.WorkspaceID, args.SessionID)
		if err != nil {
			return nil, err
		}
		if err := a.closeSession(ctx, h, cmd.WorkspaceID, id); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("%w: command %q", errUnknownAction, cmd.ID)
	}
	return nil, a.render(ctx, h, cmd.WorkspaceID)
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
		return created, h.FocusNode(ctx, cmd.WorkspaceID, sectionID, mainSlot, created.ID)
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

func (a *app) add(ctx context.Context, h *pluginsdk.Host, workspaceID string, args newArgs, show bool, own owner) (newResult, string, error) {
	env := own.env(ctx, h, workspaceID)
	a.mu.Lock()
	defer a.mu.Unlock()
	created, title, err := a.create(ctx, h, workspaceID, args, show, own, env)
	if err != nil {
		return newResult{}, "", err
	}
	return created, title, a.render(ctx, h, workspaceID)
}

func (a *app) busEvent(ctx context.Context, h *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ev.Topic == contract.TopicUIScreen {
		a.screen(ctx, h, ev)
		return
	}
	workspaceID, err := a.eventWorkspace(ev)
	if err != nil {
		fmt.Fprintln(os.Stderr, "terminals:", ev.Topic, err)
		return
	}
	if ev.Topic == contract.TopicSessionRemoved {
		var gone contract.SessionGone
		if err := json.Unmarshal(ev.Payload, &gone); err == nil && workspaceID != "" {
			if err := a.dropRecord(ctx, h, gone.ID); err != nil {
				fmt.Fprintln(os.Stderr, "terminals: forget:", err)
			}
		}
	}
	if workspaceID == "" {
		return
	}
	if ev.Topic == contract.TopicSessionExited {
		a.leaveEnded(ctx, h, workspaceID)
	}
	if err := a.render(ctx, h, workspaceID); err != nil {
		fmt.Fprintln(os.Stderr, "terminals: render:", err)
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

func (a *app) screen(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.Event) {
	var screen contract.UIScreen
	if err := json.Unmarshal(ev.Payload, &screen); err != nil {
		fmt.Fprintln(os.Stderr, "terminals:", ev.Topic, err)
		return
	}
	changed, err := a.used(ctx, h, screen)
	if err == nil && changed {
		err = a.render(ctx, h, screen.Workspace)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "terminals: screen:", err)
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
		delete(a.rendered, deleted.Workspace)
		delete(a.published, deleted.Workspace)
		delete(a.front, deleted.Workspace)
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

func (a *app) act(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) error {
	switch ev.Action {
	case "select":
		var id string
		if err := json.Unmarshal(ev.Value, &id); err != nil {
			return fmt.Errorf("select value: %w", err)
		}
		return h.StorageSet(ctx, selectedKey(ev.WorkspaceID), id)
	case "close":
		selected, err := a.selected(ctx, h, ev.WorkspaceID)
		if err != nil {
			return err
		}
		return a.closeSession(ctx, h, ev.WorkspaceID, selected)
	}
	return fmt.Errorf("%w: %q", errUnknownAction, ev.Action)
}

func (a *app) create(ctx context.Context, h *pluginsdk.Host, workspaceID string, args newArgs, show bool, own owner, env []string) (newResult, string, error) {
	title := args.Title
	if title == "" {
		sessions, err := h.ListSessions(ctx, workspaceID, true)
		if err != nil {
			return newResult{}, "", err
		}
		title = titlePrefix + strconv.Itoa(maxNumber(sessions)+1)
	}
	w, err := h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return newResult{}, "", err
	}
	s, err := a.spawn(ctx, h, workspaceID, title, cmp.Or(args.Cwd, args.Root), args.Command, env)
	if err != nil {
		return newResult{}, "", err
	}
	r := record{ID: s.ID, Root: rootOf(w.Paths(), s.Cwd), ByAgent: own.byAgent(), Caller: own.caller, Opener: own.opener, Once: args.Once}
	if show {
		r.LastUsed = a.stamp()
	}
	if err := a.saveRecord(ctx, h, s.ID, r); err != nil {
		return newResult{}, "", err
	}
	created := newResult{Session: s.ID, ID: r.ID}
	if !show {
		return created, title, nil
	}
	return created, title, h.StorageSet(ctx, selectedKey(workspaceID), s.ID)
}

func (a *app) restartSelected(ctx context.Context, h *pluginsdk.Host, workspaceID string) error {
	a.mu.Lock()
	selected, err := a.selected(ctx, h, workspaceID)
	a.mu.Unlock()
	if err != nil {
		return err
	}
	sessions, err := h.ListSessions(ctx, workspaceID, true)
	if err != nil {
		return err
	}
	ended := func(s pluginsdk.Session) bool {
		return s.ID == selected && s.State != contract.SessionStateRunning
	}
	if !slices.ContainsFunc(sessions, ended) {
		return nil
	}
	return a.restart(ctx, h, workspaceID, selected)
}

func (a *app) restart(ctx context.Context, h *pluginsdk.Host, workspaceID, id string) error {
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
	a.mu.Lock()
	defer a.mu.Unlock()
	old, r, ok, err := a.find(ctx, h, workspaceID, r.ID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: %q", errUnknownTerminal, id)
	}
	r.Caller, r.Opener, r.Once = own.caller, own.opener, false
	if err := a.replace(ctx, h, workspaceID, old, r, env); err != nil {
		return err
	}
	return a.render(ctx, h, workspaceID)
}

func (a *app) replace(ctx context.Context, h *pluginsdk.Host, workspaceID string, old pluginsdk.Session, r record, env []string) error {
	selected, err := a.selected(ctx, h, workspaceID)
	if err != nil {
		return err
	}
	s, err := a.spawn(ctx, h, workspaceID, old.Title, old.Cwd, nil, env)
	if err != nil {
		return err
	}
	if err := a.saveRecord(ctx, h, s.ID, r); err != nil {
		return err
	}
	if old.ID == selected {
		if err := h.StorageSet(ctx, selectedKey(workspaceID), s.ID); err != nil {
			return err
		}
	}
	return a.removeSession(ctx, h, old)
}

func (a *app) closeSession(ctx context.Context, h *pluginsdk.Host, workspaceID, id string) error {
	sessions, err := h.ListSessions(ctx, workspaceID, true)
	if err != nil {
		return err
	}
	idx := slices.IndexFunc(sessions, func(s pluginsdk.Session) bool { return s.ID == id })
	if idx < 0 {
		return nil
	}
	if err := a.removeSession(ctx, h, sessions[idx]); err != nil {
		return err
	}
	selected, err := a.selected(ctx, h, workspaceID)
	if err != nil || selected != id {
		return err
	}
	rest := slices.Delete(slices.Clone(sessions), idx, idx+1)
	next := ""
	if len(rest) > 0 {
		next = rest[0].ID
	}
	return h.StorageSet(ctx, selectedKey(workspaceID), next)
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

func (a *app) spawn(ctx context.Context, h *pluginsdk.Host, workspaceID, title, cwd string, command, env []string) (pluginsdk.Session, error) {
	req := pluginsdk.SessionRequest{WorkspaceID: workspaceID, Title: title, Cwd: cwd, Command: command, Env: env}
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

func (a *app) render(ctx context.Context, h *pluginsdk.Host, workspaceID string) error {
	return a.renderChanged(ctx, h, workspaceID, false)
}

func (a *app) renderChanged(ctx context.Context, h *pluginsdk.Host, workspaceID string, changedOnly bool) error {
	sessions, err := h.ListSessions(ctx, workspaceID, true)
	if err != nil {
		return err
	}
	selected, err := a.selected(ctx, h, workspaceID)
	if err != nil {
		return err
	}
	terminals := make([]terminal, 0, len(sessions))
	for _, s := range sessions {
		a.known[s.ID] = workspaceID
		r, err := a.record(ctx, h, workspaceID, s)
		if err != nil {
			return err
		}
		terminals = append(terminals, terminal{ID: s.ID, Activity: contract.ActivityID(h.PluginID(), r.ID), Title: cmp.Or(r.Title, s.Title), State: s.State, ExitCode: s.ExitCode, OutputAt: s.OutputAt})
	}
	if err := a.publish(ctx, h, workspaceID, sessions); err != nil {
		return err
	}
	resolved := resolveSelection(terminals, selected)
	if resolved != selected {
		if err := a.persistSelection(ctx, h, workspaceID, resolved); err != nil {
			return err
		}
		selected = resolved
	}
	for i, s := range sessions {
		if terminals[i].Bell, err = a.unseenBell(ctx, h, s, s.ID == selected); err != nil {
			return err
		}
	}
	running := slices.ContainsFunc(terminals, func(t terminal) bool { return t.State == contract.SessionStateRunning })
	return a.show(ctx, h, workspaceID, views{sidebar: sidebarView(terminals, selected, time.Now()), main: mainView(terminals, selected), running: running}, changedOnly)
}

func (a *app) unseenBell(ctx context.Context, h *pluginsdk.Host, s pluginsdk.Session, selected bool) (bool, error) {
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
	if !s.BellAt.After(seen) {
		return false, nil
	}
	if !selected {
		return true, nil
	}
	a.seen[s.ID] = *s.BellAt
	return false, h.StorageSet(ctx, bellKey(s.ID), *s.BellAt)
}

func (a *app) show(ctx context.Context, h *pluginsdk.Host, workspaceID string, v views, changedOnly bool) error {
	last, ok := a.rendered[workspaceID]
	ok = ok && changedOnly
	if !ok || !reflect.DeepEqual(last.sidebar, v.sidebar) {
		if _, err := h.Render(ctx, workspaceID, sidebarSlot, v.sidebar); err != nil {
			return err
		}
		last.sidebar = v.sidebar
		a.rendered[workspaceID] = last
	}
	if !ok || !reflect.DeepEqual(last.main, v.main) {
		if _, err := h.Render(ctx, workspaceID, mainSlot, v.main); err != nil {
			return err
		}
	}
	a.rendered[workspaceID] = v
	return nil
}

func (a *app) persistSelection(ctx context.Context, h *pluginsdk.Host, workspaceID, id string) error {
	if id == "" {
		return h.StorageDelete(ctx, selectedKey(workspaceID))
	}
	return h.StorageSet(ctx, selectedKey(workspaceID), id)
}

func (a *app) selected(ctx context.Context, h *pluginsdk.Host, workspaceID string) (string, error) {
	var id string
	_, err := h.StorageGet(ctx, selectedKey(workspaceID), &id)
	return id, err
}

func busy(ctx context.Context, h *pluginsdk.Host, workspaceID, id string) (busyResult, error) {
	sessions, err := h.ListSessions(ctx, workspaceID, true)
	if err != nil {
		return busyResult{}, err
	}
	idx := slices.IndexFunc(sessions, func(s pluginsdk.Session) bool { return s.ID == id })
	if idx < 0 || sessions[idx].State != contract.SessionStateRunning || sessions[idx].ChildPID <= 0 {
		return busyResult{}, nil
	}
	nodes, err := h.ProcessTree(ctx, workspaceID, id)
	if err != nil {
		return busyResult{}, err
	}
	newest, ok := newestDescendant(nodes, sessions[idx].ChildPID)
	if !ok {
		return busyResult{}, nil
	}
	return busyResult{Busy: true, Process: newest.Comm}, nil
}

func newestDescendant(nodes []pluginsdk.ProcessNode, root int) (pluginsdk.ProcessInfo, bool) {
	children := make(map[int][]pluginsdk.ProcessInfo, len(nodes))
	for _, n := range nodes {
		children[n.Process.PPID] = append(children[n.Process.PPID], n.Process)
	}
	var newest pluginsdk.ProcessInfo
	found := false
	queue := []int{root}
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		for _, p := range children[pid] {
			if !found || p.StartTime.After(newest.StartTime) || (p.StartTime.Equal(newest.StartTime) && p.PID > newest.PID) {
				newest, found = p, true
			}
			queue = append(queue, p.PID)
		}
	}
	return newest, found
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

func selectedKey(workspaceID string) string {
	return "selected/" + workspaceID
}

func bellKey(sessionID string) string {
	return "bellSeen/" + sessionID
}
