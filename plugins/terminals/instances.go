package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
)

const (
	instancesTopic = "terminals.instances"
	closedTopic    = "terminals.closed"
	recordPrefix   = "terminal/"
	terminalGlyph  = "terminal"
	terminalWord   = "terminal"
)

var errUnknownTerminal = pluginsdk.WithReason(contract.ReasonGone, errors.New("unknown terminal"))

type record struct {
	ID       string `json:"id"`
	Root     string `json:"root"`
	Title    string `json:"title,omitempty"`
	LastUsed int64  `json:"lastUsed,omitempty"`
	ByAgent  bool   `json:"byAgent,omitempty"`
	Caller   string `json:"caller,omitempty"`
	Opener   string `json:"opener,omitempty"`
	Once     bool   `json:"once,omitempty"`
	Editor   bool   `json:"editor,omitempty"`
	WorkRoot string `json:"workRoot,omitempty"`
	WorkFrom string `json:"workFrom,omitempty"`

	nvim bool
	real string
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
		inside := gitrepo.Within(cwd, f)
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
	sessions, err := ownSessions(ctx, h, workspaceID)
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

func (a *app) instances(ctx context.Context, h *pluginsdk.Host, workspaceID string, sessions []pluginsdk.Session) ([]contract.TerminalInstance, error) {
	out := make([]contract.TerminalInstance, 0, len(sessions))
	for _, s := range sessions {
		r, err := a.record(ctx, h, workspaceID, s)
		if err != nil {
			return nil, err
		}
		out = append(out, contract.TerminalInstance{ID: r.ID, Title: cmp.Or(r.Title, s.Title), Root: r.Root, Session: s.ID,
			Exited: s.State != contract.SessionStateRunning, LastUsed: r.LastUsed, ByAgent: r.ByAgent, Caller: r.Caller, Once: r.Once, Editor: r.Editor, Nvim: r.nvim || r.Editor, WorkRoot: r.WorkRoot})
	}
	slices.SortFunc(out, func(x, y contract.TerminalInstance) int { return strings.Compare(x.ID, y.ID) })
	return out, nil
}

func (a *app) publish(ctx context.Context, h *pluginsdk.Host, workspaceID string, sessions []pluginsdk.Session) error {
	list, err := a.instances(ctx, h, workspaceID, sessions)
	if err != nil {
		return err
	}
	a.placed(ctx, h, workspaceID, list)
	if err := pluginsdk.PublishActivities(ctx, h, workspaceID, h.PluginID(), activities(h.PluginID(), list)); err != nil {
		return err
	}
	if last, ok := a.published[workspaceID]; ok && slices.Equal(last, list) {
		return nil
	}
	if _, err := h.Publish(ctx, instancesTopic, contract.TerminalInstances{Workspace: workspaceID, Instances: list}); err != nil {
		return err
	}
	a.published[workspaceID] = list
	return nil
}

func (r record) row(plugin string, s pluginsdk.Session, asking map[string]bool) terminal {
	t := terminal{ID: r.ID, Session: s.ID, Activity: contract.ActivityID(plugin, r.ID), Title: cmp.Or(r.Title, s.Title), State: s.State, ExitCode: s.ExitCode, OutputAt: s.OutputAt, Editor: r.Editor || old(s), Dot: r.nvim && asking[r.real]}
	if r.nvim || t.Editor {
		t.Root = cmp.Or(r.WorkRoot, r.Root)
	}
	return t
}

func (a *app) closeEnded(ctx context.Context, h *pluginsdk.Host, workspaceID string) ([]string, error) {
	sessions, err := h.ListSessions(ctx, workspaceID, true)
	if err != nil {
		return nil, err
	}
	var closed []string
	for _, s := range sessions {
		if endedOld(s) {
			if err := a.removeSession(ctx, h, s); err != nil {
				fmt.Fprintln(os.Stderr, "terminals: remove an old editor:", err)
				continue
			}
			closed = append(closed, contract.ActivityID(h.PluginID(), s.ID))
			continue
		}
		r, err := a.record(ctx, h, workspaceID, s)
		if err != nil {
			return closed, err
		}
		if !endsOnce(r, s) {
			continue
		}
		if err := a.closeSession(ctx, h, workspaceID, s.ID); err != nil {
			return closed, err
		}
		closed = append(closed, contract.ActivityID(h.PluginID(), r.ID))
	}
	return closed, nil
}

func endsOnce(r record, s pluginsdk.Session) bool {
	return r.Once && s.State == contract.SessionStateExited && s.ExitCode != nil && *s.ExitCode == 0
}

func activities(plugin string, list []contract.TerminalInstance) []contract.Activity {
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

func (a *app) listInstances(ctx context.Context, h *pluginsdk.Host, workspaceID string) ([]contract.TerminalInstance, error) {
	sessions, err := ownSessions(ctx, h, workspaceID)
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
	if cmd.ID == cmdid.TerminalsRestart {
		return a.restart(ctx, h, cmd.WorkspaceID, args.ID, false)
	}
	if args.ID == "" {
		return errNoTerminal
	}
	title := strings.TrimSpace(args.Title)
	if title == "" {
		return errEmptyTitle
	}
	return a.change(ctx, h, cmd.WorkspaceID, func() error {
		s, r, ok, err := a.find(ctx, h, cmd.WorkspaceID, args.ID)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: %q", errUnknownTerminal, args.ID)
		}
		r.Title = title
		return a.saveRecord(ctx, h, s.ID, r)
	})
}
