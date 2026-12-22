package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
)

var errUnconverted = errors.New("the stored memory.engine is of an older Clubmate and is not converted yet")

func (a *app) resolveWorkspace(ctx context.Context, in string) (pluginsdk.Workspace, error) {
	list, err := a.h.ListWorkspaces(ctx)
	if err != nil {
		return pluginsdk.Workspace{}, err
	}
	return pickWorkspace(list, in)
}

func pickWorkspace(list []pluginsdk.Workspace, in string) (pluginsdk.Workspace, error) {
	name := strings.TrimSpace(in)
	if name == "" {
		return pluginsdk.Workspace{}, fmt.Errorf("in is empty: name one workspace, in=<name or id>; workspaces: %s", workspaceNames(list))
	}
	var named []pluginsdk.Workspace
	for _, ws := range list {
		if ws.ID == name {
			return ws, nil
		}
		if strings.EqualFold(strings.TrimSpace(ws.Name), name) {
			named = append(named, ws)
		}
	}
	switch len(named) {
	case 0:
		return pluginsdk.Workspace{}, fmt.Errorf("no workspace %q; workspaces: %s", name, workspaceNames(list))
	case 1:
		return named[0], nil
	}
	ids := make([]string, 0, len(named))
	for _, ws := range named {
		ids = append(ids, ws.ID)
	}
	return pluginsdk.Workspace{}, fmt.Errorf("%d workspaces are named %q: give the id, one of %s", len(named), name, strings.Join(ids, ", "))
}

func workspaceNames(list []pluginsdk.Workspace) string {
	if len(list) == 0 {
		return "none"
	}
	names := make([]string, 0, len(list))
	for _, ws := range list {
		names = append(names, ws.Name)
	}
	return strings.Join(names, ", ")
}

func (a *app) onWorkspaces(ctx context.Context) ([]pluginsdk.Workspace, error) {
	list, err := a.h.ListWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(list), func(ws pluginsdk.Workspace) bool { return !a.on(ws.ID) }), nil
}

func (a *app) reposOf(ctx context.Context, workspaces ...pluginsdk.Workspace) ([]string, error) {
	var out []string
	for _, ws := range workspaces {
		for _, f := range ws.Folders {
			repo, err := a.repoOf(ctx, f.Path)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err != nil || repo == "" || skippedRepo(repo) || slices.Contains(out, repo) {
				continue
			}
			out = append(out, repo)
		}
	}
	slices.Sort(out)
	return out, nil
}

func (a *app) claimedRepos(ctx context.Context, workspaces ...pluginsdk.Workspace) (map[string]bool, error) {
	out := map[string]bool{}
	for _, ws := range workspaces {
		for _, f := range ws.Folders {
			repo, err := a.repoOf(ctx, f.Path)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err != nil || repo == "" {
				repo = folderRepo(f.Path)
			}
			out[repo] = true
		}
	}
	return out, nil
}

func folderRepo(path string) string {
	if root, ok := gitrepo.RepoRoot(path); ok {
		path = root
	}
	return gitrepo.Canonical(path)
}

func skippedRepo(repo string) bool {
	return strings.Contains(repo, "/.worktrees/") || strings.HasPrefix(repo, "/private/tmp/") || strings.HasPrefix(repo, "/tmp/")
}
