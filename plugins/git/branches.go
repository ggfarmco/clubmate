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

const (
	maxLocalBranches  = 1500
	maxRemoteBranches = 500
	leavingMarker     = "you are leaving"
)

var (
	errUnknownBranch = errors.New("unknown branch")
	errSwitchArgs    = errors.New("invalid_params: git.branch-switch needs repo, root and branch")
)

func listBranches(ctx context.Context, h *pluginsdk.Host, workspaceID string) ([]branchInfo, error) {
	list := []branchInfo{}
	err := eachFolder(ctx, h, workspaceID, func(f *folder) error {
		local, remote, err := gitrepo.RecentBranches(ctx, f.Checkout.Path)
		if err != nil {
			return gitError(nil, err)
		}
		remotes, err := gitrepo.Remotes(ctx, f.Checkout.Path)
		if err != nil {
			return gitError(nil, err)
		}
		taken := map[string]bool{}
		for _, t := range f.Trees {
			if t.Branch != "" {
				taken[t.Branch] = true
			}
		}
		var locals, tracking []branchInfo
		for _, b := range local {
			if !taken[b] {
				locals = append(locals, branchInfo{Repo: f.Repo, Name: b})
			}
			taken[b] = true
		}
		for _, b := range remote {
			if name, ok := localName(b, remotes); ok && !taken[name] {
				tracking = append(tracking, branchInfo{Repo: f.Repo, Name: b, Remote: true})
			}
		}
		list = append(list, locals[:min(len(locals), maxLocalBranches)]...)
		list = append(list, tracking[:min(len(tracking), maxRemoteBranches)]...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}

func prepareBranchSwitch(ctx context.Context, h *pluginsdk.Host, workspaceID string, args worktreeArgs) (opFunc, error) {
	if args.Repo == "" || args.Root == "" || args.Branch == "" {
		return nil, errSwitchArgs
	}
	f, err := gitFolder(ctx, h, workspaceID, args.Repo)
	if err != nil {
		return nil, err
	}
	if f.unseen {
		return nil, errLookFirst
	}
	cur, ok := f.treeAt(args.Root)
	if !ok {
		return nil, errNotWorktree
	}
	root := f.rootIn(cur)
	if err := validBranch(ctx, cur.Path, args.Branch); err != nil {
		return nil, err
	}
	local, track := args.Branch, ""
	if !hasRef(ctx, cur.Path, headsPrefix+local) {
		remotes, err := gitrepo.Remotes(ctx, cur.Path)
		if err != nil {
			return nil, gitError(nil, err)
		}
		name, ok := localName(args.Branch, remotes)
		if !ok || !hasRef(ctx, cur.Path, remotesPrefix+args.Branch) {
			return nil, fmt.Errorf("%w %s", errUnknownBranch, args.Branch)
		}
		local = name
		if !hasRef(ctx, cur.Path, headsPrefix+local) {
			track = args.Branch
		}
	}
	if i := slices.IndexFunc(f.Trees, func(t gitrepo.Worktree) bool { return !t.Bare && t.Branch == local }); i >= 0 {
		t := f.Trees[i]
		return func(context.Context, *opReport) (string, error) { return f.rootIn(t), nil }, nil
	}
	users := consumers{h: h, workspaceID: workspaceID}
	// git changes the whole checkout, also when the workspace folder is a part of it.
	if err := users.switching(ctx, cur.Path); err != nil {
		return nil, err
	}
	switchArgs := []string{"switch", "--no-guess", "--", local}
	if track != "" {
		switchArgs = []string{"switch", "--track", "--", track}
	}
	return func(ctx context.Context, report *opReport) (string, error) {
		stderr, err := mutateNotice(ctx, cur.Path, switchArgs...)
		if err != nil {
			return "", err
		}
		if text := leftBehind(stderr); text != "" {
			report.notice = text
		}
		logError("switched "+root, users.switched(ctx, cur.Path))
		return root, nil
	}, nil
}

func leftBehind(stderr string) string {
	at := strings.Index(stderr, leavingMarker)
	if at < 0 {
		return ""
	}
	start := strings.LastIndex(stderr[:at], "\n") + 1
	paragraphs := strings.SplitN(stderr[start:], "\n\n", 3)
	return strings.Join(strings.Fields(strings.Join(paragraphs[:min(2, len(paragraphs))], " ")), " ")
}

func localName(ref string, remotes []string) (string, bool) {
	best := ""
	for _, r := range remotes {
		if strings.HasPrefix(ref, r+"/") && len(r) > len(best) {
			best = r
		}
	}
	if best == "" || len(ref) == len(best)+1 {
		return "", false
	}
	return ref[len(best)+1:], true
}
