package main

import (
	"context"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/editors/internal/launch"
)

type worktreeArgs struct {
	Root string `json:"root"`
	From string `json:"from"`
}

func (a *app) worktreeCommand(ctx context.Context, cmd pluginsdk.CommandRun) (any, bool, error) {
	if cmd.ID != cmdid.EditorsOpenWorktree {
		return nil, false, nil
	}
	return handled(cmd, func(args worktreeArgs) (any, error) {
		return a.launch.OpenWorktree(ctx, launch.OpenWorktree{Workspace: cmd.WorkspaceID, Root: args.Root, From: args.From, Who: whoOf(cmd)})
	})
}
