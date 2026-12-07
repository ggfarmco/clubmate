package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/cmdid"
	"clubmate/plugins/internal/gitrepo"
)

const (
	instancesTopic = "terminals.instances"
	recordPrefix   = "terminal/"
	listSlot       = "terminals.list"
	terminalGlyph  = "terminal"
	terminalWord   = "terminal"
)

var errUnknownTerminal = errors.New("unknown terminal")

type record struct {
	ID       string `json:"id"`
	Root     string `json:"root"`
	Title    string `json:"title,omitempty"`
	LastUsed int64  `json:"lastUsed,omitempty"`
	ByAgent  bool   `json:"byAgent,omitempty"`
}

type instance struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Root     string `json:"root"`
	Session  string `json:"session"`
	Exited   bool   `json:"exited"`
	LastUsed int64  `json:"lastUsed"`
	ByAgent  bool   `json:"byAgent,omitempty"`
	Process  string `json:"process,omitempty"`
}

type instancesEvent struct {
	Workspace string     `json:"workspace"`
	Instances []instance `json:"instances"`
}

type idArgs struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

func rootOf(folders []string, cwd string) string {
	if cwd == "" {
		return ""
	}
	cwd = filepath.Clean(cwd)
	root, _ := gitrepo.RepoRoot(cwd)
	for _, f := range folders {
		inside := cwd == f || strings.HasPrefix(cwd, f+string(filepath.Separator))
		if inside && len(f) > len(root) {
			root = f
		}
	}
	return cmp.Or(root, cwd)
}

func (a *app) record(ctx context.Context, h *pluginsdk.Host, workspaceID string, s pluginsdk.Session) (record, error) {
	if r, ok := a.records[s.ID]; ok {
		return r, nil
	}
	var r record
	found, err := h.StorageGet(ctx, recordPrefix+s.ID, &r)
	if err != nil {
		return record{}, err
	}
	if found {
		a.records[s.ID] = r
		return r, nil
	}
	w, err := h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return record{}, err
	}
	r = record{ID: s.ID, Root: rootOf(w.Paths(), s.Cwd)}
	return r, a.saveRecord(ctx, h, s.ID, r)
}

func (a *app) saveRecord(ctx context.Context, h *pluginsdk.Host, sessionID string, r record) error {
	if err := h.StorageSet(ctx, recordPrefix+sessionID, r); err != nil {
		return err
	}
	a.records[sessionID] = r
	return nil
}

func (a *app) dropRecord(ctx context.Context, h *pluginsdk.Host, sessionID string) error {
	delete(a.records, sessionID)
	return h.StorageDelete(ctx, recordPrefix+sessionID)
}

func (a *app) find(ctx context.Context, h *pluginsdk.Host, workspaceID, id string) (pluginsdk.Session, record, bool, error) {
	sessions, err := h.ListSessions(ctx, workspaceID, true)
	if err != nil {
		return pluginsdk.Session{}, record{}, false, err
	}
	if i := slices.IndexFunc(sessions, func(s pluginsdk.Session) bool { return s.ID == id }); i >= 0 {
		r, err := a.record(ctx, h, workspaceID, sessions[i])
		return sessions[i], r, err == nil, err
	}
	for _, s := range sessions {
		r, err := a.record(ctx, h, workspaceID, s)
		if err != nil {
			return pluginsdk.Session{}, record{}, false, err
		}
		if r.ID == id {
			return s, r, true, nil
		}
	}
	return pluginsdk.Session{}, record{}, false, nil
}

func (a *app) sessionOf(ctx context.Context, h *pluginsdk.Host, workspaceID, id string) (string, error) {
	s, _, ok, err := a.find(ctx, h, workspaceID, id)
	if err != nil || !ok {
		return id, err
	}
	return s.ID, nil
}

func (a *app) instances(ctx context.Context, h *pluginsdk.Host, workspaceID string, sessions []pluginsdk.Session) ([]instance, error) {
	out := make([]instance, 0, len(sessions))
	for _, s := range sessions {
		r, err := a.record(ctx, h, workspaceID, s)
		if err != nil {
			return nil, err
		}
		out = append(out, instance{ID: r.ID, Title: cmp.Or(r.Title, s.Title), Root: r.Root, Session: s.ID,
			Exited: s.State != contract.SessionStateRunning, LastUsed: r.LastUsed, ByAgent: r.ByAgent})
	}
	slices.SortFunc(out, func(x, y instance) int { return strings.Compare(x.ID, y.ID) })
	return out, nil
}

func (a *app) publish(ctx context.Context, h *pluginsdk.Host, workspaceID string, sessions []pluginsdk.Session) error {
	list, err := a.instances(ctx, h, workspaceID, sessions)
	if err != nil {
		return err
	}
	if err := pluginsdk.PublishActivities(ctx, h, workspaceID, h.PluginID(), activities(h.PluginID(), list)); err != nil {
		return err
	}
	if last, ok := a.published[workspaceID]; ok && slices.Equal(last, list) {
		return nil
	}
	if _, err := h.Publish(ctx, instancesTopic, instancesEvent{Workspace: workspaceID, Instances: list}); err != nil {
		return err
	}
	a.published[workspaceID] = list
	return nil
}

func activities(plugin string, list []instance) []contract.Activity {
	out := make([]contract.Activity, 0, len(list))
	for _, in := range list {
		state := contract.StateRunning
		if in.Exited {
			state = contract.StateExited
		}
		out = append(out, contract.Activity{
			ID: contract.ActivityID(plugin, in.ID), Kind: contract.ActivityTerminal, Title: in.Title,
			Glyph: terminalGlyph, Root: in.Root, State: state, Word: terminalWord,
		})
	}
	return out
}

func (a *app) suggest(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	var args pluginsdk.SuggestArgs
	if err := json.Unmarshal(cmd.Args, &args); err != nil {
		return nil, fmt.Errorf("terminals.suggest args: %w", err)
	}
	sessions, err := h.ListSessions(ctx, cmd.WorkspaceID, true)
	if err != nil {
		return nil, err
	}
	list, err := a.instances(ctx, h, cmd.WorkspaceID, sessions)
	if err != nil {
		return nil, err
	}
	root := gitrepo.Canonical(args.Root)
	return pluginsdk.Suggest(activities(h.PluginID(), list), args, func(act contract.Activity) (string, int, bool) {
		sameRoot := args.Root != "" && gitrepo.Canonical(act.Root) == root
		switch {
		case sameRoot && act.State == contract.StateRunning:
			return pluginsdk.ReasonSameWorktree, 0, true
		case sameRoot:
			return pluginsdk.ReasonSameWorktree, 1, true
		case args.Root == "" && act.State == contract.StateRunning:
			return pluginsdk.ReasonRunning, 2, true
		}
		return "", 0, false
	}), nil
}

func (a *app) listInstances(ctx context.Context, h *pluginsdk.Host, workspaceID string) ([]instance, error) {
	sessions, err := h.ListSessions(ctx, workspaceID, true)
	if err != nil {
		return nil, err
	}
	list, err := a.instances(ctx, h, workspaceID, sessions)
	if err != nil {
		return nil, err
	}
	for i := range list {
		j := slices.IndexFunc(sessions, func(s pluginsdk.Session) bool { return s.ID == list[i].Session })
		if list[i].Exited || sessions[j].ChildPID <= 0 {
			continue
		}
		nodes, err := h.ProcessTree(ctx, workspaceID, list[i].Session)
		if err != nil {
			return nil, err
		}
		list[i].Process = foreground(nodes, sessions[j].ChildPID)
	}
	return list, nil
}

func foreground(nodes []pluginsdk.ProcessNode, shell int) string {
	var newest pluginsdk.ProcessInfo
	for _, n := range nodes {
		if p := n.Process; p.PPID == shell && !p.StartTime.Before(newest.StartTime) {
			newest = p
		}
	}
	if len(newest.Args) == 0 {
		return newest.Comm
	}
	return strings.Join(append([]string{filepath.Base(newest.Args[0])}, newest.Args[1:]...), " ")
}

func shownTerminals(screen contract.UIScreen) []string {
	var ids []string
	add := func(id string) {
		if id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	for _, item := range append([]string{screen.Keys}, screen.OnScreen...) {
		if id, ok := strings.CutPrefix(item, "terminal:"); ok {
			add(id)
		}
	}
	for _, id := range contract.LocalIDs(append([]string{screen.ViewsKeys}, append(slices.Clone(screen.Views), screen.ViewsBehind...)...), sectionID) {
		add(id)
	}
	return ids
}

func (a *app) used(ctx context.Context, h *pluginsdk.Host, screen contract.UIScreen) (bool, error) {
	ids := shownTerminals(screen)
	before := a.front[screen.Workspace]
	front := make(map[string]bool, len(ids))
	var fresh []string
	for _, id := range ids {
		front[id] = true
		if !before[id] {
			fresh = append(fresh, id)
		}
	}
	a.front[screen.Workspace] = front
	changed := false
	for _, id := range slices.Backward(fresh) {
		s, r, ok, err := a.find(ctx, h, screen.Workspace, id)
		if err != nil {
			return changed, err
		}
		if !ok {
			continue
		}
		r.LastUsed = a.stamp()
		if err := a.saveRecord(ctx, h, s.ID, r); err != nil {
			return changed, err
		}
		changed = true
	}
	return changed, nil
}

func (a *app) stamp() int64 {
	a.clock = max(a.clock+1, time.Now().UnixMilli())
	return a.clock
}

func (a *app) userCommand(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun) error {
	if cmd.Agent || cmd.Caller != "" {
		return fmt.Errorf("%w: %s", errUserOnly, cmd.ID)
	}
	var args idArgs
	if err := json.Unmarshal(cmd.Args, &args); err != nil {
		return fmt.Errorf("%s args: %w", cmd.ID, err)
	}
	s, r, ok, err := a.find(ctx, h, cmd.WorkspaceID, args.ID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: %q", errUnknownTerminal, args.ID)
	}
	if cmd.ID == cmdid.TerminalsRename {
		title := strings.TrimSpace(args.Title)
		if title == "" {
			return errEmptyTitle
		}
		r.Title = title
		return a.saveRecord(ctx, h, s.ID, r)
	}
	selected, err := a.selected(ctx, h, cmd.WorkspaceID)
	if err != nil {
		return err
	}
	_, err = a.replace(ctx, h, cmd.WorkspaceID, s, selected)
	return err
}
