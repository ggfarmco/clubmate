package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorcall"
	"clubmate/plugins/internal/editorroot"
	"clubmate/plugins/internal/gitrepo"
)

const (
	agentsPlugin  = "agents"
	editorsPlugin = "editors"
)

var errUnsettled = errors.New("the editors may still connect again")

type linkedReply struct {
	Links   []editorLink `json:"links"`
	Settled bool         `json:"settled"`
}

func (a *app) linkedChanged(ctx context.Context, h *pluginsdk.Host) {
	for _, workspaceID := range a.linked.Stale(func(string) bool { return true }) {
		a.askPlaces(ctx, h, workspaceID)
	}
}

func (a *app) waitingChanged(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.Event) {
	var list contract.Activities
	if json.Unmarshal(ev.Payload, &list) != nil || list.Plugin != agentsPlugin {
		return
	}
	w, err := h.GetWorkspace(ctx, list.Workspace)
	if err != nil {
		pluginsdk.LogError(sectionID, "read the workspace of the waiting sessions", err)
		return
	}
	now := asks{seq: ev.Seq, roots: askingIn(list.List, w)}
	if a.keepAsking(w.ID, now) {
		pluginsdk.LogError(sectionID, "draw the waiting sessions", a.change(ctx, h, w.ID, func() error { return nil }))
	}
}

// keepAsking says whether a list that was read before must be drawn again.
func (a *app) keepAsking(workspaceID string, now asks) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	was, known := a.asking[workspaceID]
	if known && was.seq > now.seq {
		return false
	}
	a.asking[workspaceID] = now
	a.viewMu.Lock()
	defer a.viewMu.Unlock()
	return a.views[workspaceID] != nil && !maps.Equal(was.roots, now.roots)
}

func askingIn(list []contract.Activity, w pluginsdk.Workspace) map[string]bool {
	return dottedRoots(waitingRoots(list, gitrepo.Canonical), homeTree(w))
}

func (a *app) loadAsking(ctx context.Context, h *pluginsdk.Host, w pluginsdk.Workspace) error {
	a.mu.Lock()
	_, known := a.asking[w.ID]
	a.mu.Unlock()
	if known {
		return nil
	}
	var lists []contract.Activities
	if err := h.Call(ctx, "activities.list", map[string]string{"workspace": w.ID}, &lists); err != nil {
		return err
	}
	var first asks
	for _, l := range lists {
		if l.Plugin == agentsPlugin {
			first.roots = askingIn(l.List, w)
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, known := a.asking[w.ID]; !known {
		a.asking[w.ID] = first
	}
	return nil
}

func (a *app) askPlaces(ctx context.Context, h *pluginsdk.Host, workspaceID string) []editorLink {
	return a.linked.Get(ctx, workspaceID,
		func(ctx context.Context) ([]editorLink, error) { return a.readPlaces(ctx, h, workspaceID) },
		func(ctx context.Context) {
			if err := a.keepPlaces(ctx, h, workspaceID); err != nil {
				a.linked.Forget(func(id string) bool { return id == workspaceID })
				pluginsdk.LogError(sectionID, "keep the worktrees of the terminals", err)
			}
		})
}

func (a *app) readPlaces(ctx context.Context, h *pluginsdk.Host, workspaceID string) ([]editorLink, error) {
	links, err := readLinks(ctx, h, workspaceID)
	if err != nil {
		return nil, err
	}
	w, err := h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if err := a.loadAsking(ctx, h, w); err != nil {
		return nil, err
	}
	records, err := a.recordsOf(ctx, h, workspaceID)
	if err != nil {
		return nil, err
	}
	prefer := func(root string) bool {
		return slices.ContainsFunc(links, func(l editorLink) bool { return records[l.Session].Root == root })
	}
	out := make([]editorLink, 0, len(records))
	for session, r := range records {
		from, linked := workFrom(r, session, links)
		place := editorLink{Session: session, Root: r.WorkRoot, From: from, Nvim: linked || r.Editor}
		if r.WorkFrom != from || r.WorkRoot == "" {
			if place.Root = editorroot.WorkRoot(ctx, w, from, prefer); place.Root == "" {
				place.Root, place.From = from, ""
			}
		}
		out = append(out, place)
	}
	slices.SortFunc(out, func(x, y editorLink) int { return cmp.Compare(x.Session, y.Session) })
	return out, ctx.Err()
}

func readLinks(ctx context.Context, h *pluginsdk.Host, workspaceID string) ([]editorLink, error) {
	var reply linkedReply
	err := h.RunCommand(ctx, cmdid.EditorsLinked, workspaceID, struct{}{}, &reply)
	if err != nil {
		if on, _, perr := editorcall.PluginOn(ctx, h, editorsPlugin); perr == nil && !on {
			return nil, nil
		}
		return nil, err
	}
	if !reply.Settled {
		return nil, errUnsettled
	}
	return reply.Links, nil
}

func (a *app) recordsOf(ctx context.Context, h *pluginsdk.Host, workspaceID string) (map[string]record, error) {
	sessions, err := ownSessions(ctx, h, workspaceID)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make(map[string]record, len(sessions))
	for _, s := range sessions {
		if out[s.ID], err = a.record(ctx, h, workspaceID, s); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func homeTree(w pluginsdk.Workspace) string {
	paths := w.Paths()
	if len(paths) == 0 {
		return ""
	}
	i := slices.IndexFunc(paths, func(p string) bool {
		_, ok := gitrepo.RepoRoot(p)
		return ok
	})
	return gitrepo.Canonical(paths[max(i, 0)])
}

func (a *app) keepPlaces(ctx context.Context, h *pluginsdk.Host, workspaceID string) error {
	return a.change(ctx, h, workspaceID, func() error { return a.savePlaces(ctx, h, workspaceID) })
}

func (a *app) savePlaces(ctx context.Context, h *pluginsdk.Host, workspaceID string) error {
	for _, p := range a.askPlaces(ctx, h, workspaceID) {
		r, ok := a.records[p.Session]
		if !ok {
			continue
		}
		moved := r.WorkRoot != p.Root || r.WorkFrom != p.From
		r.WorkRoot, r.WorkFrom, r.nvim, r.real = p.Root, p.From, p.Nvim, gitrepo.Canonical(p.Root)
		if !moved {
			a.records[p.Session] = r
			continue
		}
		if err := a.saveRecord(ctx, h, p.Session, r); err != nil {
			return err
		}
	}
	return nil
}

func (a *app) placed(ctx context.Context, h *pluginsdk.Host, workspaceID string, list []contract.TerminalInstance) {
	places := a.askPlaces(ctx, h, workspaceID)
	unknown := func(in contract.TerminalInstance) bool {
		return !slices.ContainsFunc(places, func(p editorLink) bool { return p.Session == in.Session })
	}
	if places != nil && slices.ContainsFunc(list, unknown) {
		a.linked.Stale(func(id string) bool { return id == workspaceID })
		a.askPlaces(ctx, h, workspaceID)
	}
}
