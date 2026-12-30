package main

import (
	"context"
	"fmt"
	"os"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
)

const landForeign = "git_land lands only your own worktree or the worktree of one of your child sessions; %s is the worktree of the session %q. Ask that session to land it."

type landCheckArgs struct {
	Session  string `json:"session"`
	Worktree string `json:"worktree"`
}

type landCheckResult struct {
	Refuse string   `json:"refuse,omitempty"`
	Busy   []string `json:"busy,omitempty"`
	// Waits says that the session that lands works in the worktree and its agent starts a hook there before each call, so the folder must stay until the turn ends.
	Waits bool `json:"waits,omitempty"`
}

func (a *app) landCheckCommand(_ context.Context, cmd pluginsdk.CommandRun, args landCheckArgs) (any, error) {
	if cmd.Via != gitPlugin {
		return nil, errGitOnly
	}
	if args.Worktree == "" {
		return landCheckResult{}, nil
	}
	root := gitrepo.Canonical(args.Worktree)
	in := func(rec record) bool {
		if rec.Worktree == "" {
			return false
		}
		if _, err := os.Stat(rec.Worktree); err != nil {
			return false
		}
		top, ok := gitrepo.RepoRoot(gitrepo.Canonical(rec.Worktree))
		return ok && top == root
	}
	mine, waits := false, false
	if caller := a.session(args.Session); caller != nil {
		rec := caller.snapshot()
		waits = turnActive(rec) && checksCalls(rec) && in(rec)
		for _, s := range a.subtree(caller) {
			mine = mine || in(s.snapshot())
		}
	}
	res := landCheckResult{Waits: waits}
	for _, s := range a.allSessions() {
		rec := s.snapshot()
		if rec.ID == args.Session || rec.Workspace != cmd.WorkspaceID || rec.GateFor != nil || rec.closed() || !in(rec) {
			continue
		}
		if !mine {
			return landCheckResult{Refuse: fmt.Sprintf(landForeign, args.Worktree, rec.Title)}, nil
		}
		if turnActive(rec) {
			res.Busy = append(res.Busy, rec.Title)
		}
	}
	return res, nil
}
