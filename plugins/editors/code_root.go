package main

import (
	"context"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorroot"
)

const rootTimeout = 10 * time.Second

func (a *app) codeRootCommand(ctx context.Context, cmd pluginsdk.CommandRun) (any, bool, error) {
	if cmd.ID != cmdid.EditorsRoot {
		return nil, false, nil
	}
	return handled(cmd, func(args editorroot.CodeRootArgs) (any, error) {
		return a.launch.CodeRoot(ctx, cmd.WorkspaceID, args.Folder, whoOf(cmd))
	})
}

func (a *app) rootChanged(ctx context.Context) {
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rootTimeout)
		defer cancel()
		pluginsdk.LogError("editors", "publish the worktree in use", a.launch.RootsChanged(ctx))
	}()
}
