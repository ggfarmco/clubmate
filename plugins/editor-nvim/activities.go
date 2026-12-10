package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/tuihost"
)

const (
	nvimGlyph    = "chevron.left.forwardslash.chevron.right"
	nvimWord     = "nvim"
	agentsPlugin = "agents"
)

type worktreeRoot struct {
	root  string
	title string
}

func worktreeRoots(ctx context.Context, w pluginsdk.Workspace) []worktreeRoot {
	var out []worktreeRoot
	for _, folder := range w.Folders {
		if folder.Missing {
			continue
		}
		f, err := gitrepo.OpenFolder(ctx, folder.Path)
		if err != nil {
			out = append(out, worktreeRoot{root: folder.Path, title: filepath.Base(folder.Path)})
			continue
		}
		for _, t := range f.Trees {
			if t.Bare || f.GateTree(t) {
				continue
			}
			root := f.Mapped(t)
			out = append(out, worktreeRoot{root: root, title: cmp.Or(t.Branch, filepath.Base(root))})
		}
	}
	return out
}

func nvimActivities(plugin string, roots []worktreeRoot, instances []tuihost.Info) []contract.Activity {
	byReal := map[string]tuihost.Info{}
	for _, in := range instances {
		byReal[gitrepo.Canonical(in.Root)] = in
	}
	out := make([]contract.Activity, 0, len(roots)+len(instances))
	add := func(root, title, phase string) {
		state := contract.StateNotStarted
		switch phase {
		case tuihost.PhaseRunning, tuihost.PhaseStarting:
			state = contract.StateRunning
		case tuihost.PhaseExited:
			state = contract.StateExited
		}
		out = append(out, contract.Activity{
			ID: contract.ActivityID(plugin, root), Kind: contract.ActivityNvim, Title: title,
			Glyph: nvimGlyph, Root: root, State: state, Word: nvimWord,
		})
	}
	for _, r := range roots {
		real := gitrepo.Canonical(r.root)
		in, ok := byReal[real]
		if !ok {
			add(r.root, r.title, "")
			continue
		}
		delete(byReal, real)
		add(in.Root, r.title, in.State)
	}
	rest := slices.Collect(func(yield func(tuihost.Info) bool) {
		for _, in := range byReal {
			if !yield(in) {
				return
			}
		}
	})
	slices.SortFunc(rest, func(x, y tuihost.Info) int { return strings.Compare(x.Root, y.Root) })
	for _, in := range rest {
		add(in.Root, filepath.Base(in.Root), in.State)
	}
	return out
}

func (a *app) publishActivities(ctx context.Context, h *pluginsdk.Host, workspaceID string) {
	ctx = context.WithoutCancel(ctx)
	a.activityMu.Lock()
	defer a.activityMu.Unlock()
	if a.host.IsDeleted(workspaceID) {
		return
	}
	w, err := h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		logError("activities", err)
		return
	}
	roots := worktreeRoots(ctx, w)
	a.keepRoots(workspaceID, roots)
	list := nvimActivities(h.PluginID(), roots, a.host.Instances(workspaceID))
	if err := pluginsdk.PublishActivities(ctx, h, workspaceID, h.PluginID(), list); err != nil {
		logError("activities", err)
	}
	a.renderSidebar(ctx, h, workspaceID, list, dottedRoots(a.waitingRoots(ctx, h, workspaceID), w))
}

func waitingIn(p contract.Activities) map[string]bool {
	out := map[string]bool{}
	for _, act := range p.List {
		if act.Kind != contract.ActivitySession || act.State != contract.StateNeedsYou {
			continue
		}
		root := act.Root
		if root != "" {
			root = gitrepo.Canonical(root)
		}
		out[root] = true
	}
	return out
}

func (a *app) keepWaiting(p contract.Activities) bool {
	roots := waitingIn(p)
	a.needsMu.Lock()
	defer a.needsMu.Unlock()
	if old, ok := a.needs[p.Workspace]; ok && maps.Equal(old, roots) {
		return false
	}
	if a.needs == nil {
		a.needs = map[string]map[string]bool{}
	}
	a.needs[p.Workspace] = roots
	return true
}

func (a *app) keptWaiting(workspaceID string) (map[string]bool, bool) {
	a.needsMu.Lock()
	defer a.needsMu.Unlock()
	roots, ok := a.needs[workspaceID]
	return roots, ok
}

func (a *app) waitingRoots(ctx context.Context, h *pluginsdk.Host, workspaceID string) map[string]bool {
	if roots, ok := a.keptWaiting(workspaceID); ok {
		return roots
	}
	var lists []contract.Activities
	if err := h.Call(ctx, "activities.list", map[string]string{"workspace": workspaceID}, &lists); err != nil {
		logError("activities", err)
		return nil
	}
	found := contract.Activities{Workspace: workspaceID}
	if i := slices.IndexFunc(lists, func(l contract.Activities) bool { return l.Plugin == agentsPlugin }); i >= 0 {
		found = lists[i]
	}
	if _, ok := a.keptWaiting(workspaceID); !ok {
		a.keepWaiting(found)
	}
	roots, _ := a.keptWaiting(workspaceID)
	return roots
}

func (a *app) forgetWaiting(workspaceID string) {
	a.needsMu.Lock()
	defer a.needsMu.Unlock()
	delete(a.needs, workspaceID)
}

func dottedRoots(waiting map[string]bool, w pluginsdk.Workspace) map[string]bool {
	if !waiting[""] || len(w.Folders) == 0 {
		return waiting
	}
	paths := w.Paths()
	i := slices.IndexFunc(paths, func(p string) bool {
		_, ok := gitrepo.RepoRoot(p)
		return ok
	})
	out := maps.Clone(waiting)
	out[gitrepo.Canonical(paths[max(i, 0)])] = true
	return out
}

func (a *app) keepRoots(workspaceID string, roots []worktreeRoot) {
	a.rootsMu.Lock()
	defer a.rootsMu.Unlock()
	if a.roots == nil {
		a.roots = map[string][]worktreeRoot{}
	}
	a.roots[workspaceID] = roots
}

func (a *app) keptRoots(workspaceID string) ([]worktreeRoot, bool) {
	a.rootsMu.Lock()
	defer a.rootsMu.Unlock()
	roots, ok := a.roots[workspaceID]
	return roots, ok
}

func (a *app) forgetRoots(workspaceID string) {
	a.rootsMu.Lock()
	defer a.rootsMu.Unlock()
	delete(a.roots, workspaceID)
}

func (a *app) publishAllActivities(ctx context.Context, h *pluginsdk.Host) {
	workspaces, err := h.ListWorkspaces(ctx)
	if err != nil {
		logError("activities", err)
		return
	}
	for _, w := range workspaces {
		a.publishActivities(ctx, h, w.ID)
	}
}

func (a *app) suggest(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	var args pluginsdk.SuggestArgs
	if err := json.Unmarshal(cmd.Args, &args); err != nil {
		return nil, fmt.Errorf("suggest args: %w", err)
	}
	roots, kept := a.keptRoots(cmd.WorkspaceID)
	if !kept {
		w, err := h.GetWorkspace(ctx, cmd.WorkspaceID)
		if err != nil {
			return nil, err
		}
		roots = worktreeRoots(ctx, w)
	}
	root := gitrepo.Canonical(args.Root)
	list := nvimActivities(h.PluginID(), roots, a.host.Instances(cmd.WorkspaceID))
	if kept && args.Root != "" && !slices.ContainsFunc(list, func(act contract.Activity) bool { return gitrepo.Canonical(act.Root) == root }) {
		go a.publishActivities(ctx, h, cmd.WorkspaceID)
	}
	return pluginsdk.Suggest(list, args, func(act contract.Activity) (string, int, bool) {
		switch {
		case args.Root != "" && gitrepo.Canonical(act.Root) == root:
			return pluginsdk.ReasonSameWorktree, 0, true
		case args.Root == "" && act.State == contract.StateRunning:
			return pluginsdk.ReasonRunning, 1, true
		}
		return "", 0, false
	}), nil
}
