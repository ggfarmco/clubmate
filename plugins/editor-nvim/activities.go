package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/tuihost"
)

const (
	nvimGlyph = "chevron.left.forwardslash.chevron.right"
	nvimWord  = "nvim"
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
	list := nvimActivities(h.PluginID(), worktreeRoots(ctx, w), a.host.Instances(workspaceID))
	if err := pluginsdk.PublishActivities(ctx, h, workspaceID, h.PluginID(), list); err != nil {
		logError("activities", err)
	}
	a.renderSidebar(ctx, h, workspaceID, list)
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
	w, err := h.GetWorkspace(ctx, cmd.WorkspaceID)
	if err != nil {
		return nil, err
	}
	root := gitrepo.Canonical(args.Root)
	list := nvimActivities(h.PluginID(), worktreeRoots(ctx, w), a.host.Instances(cmd.WorkspaceID))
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
