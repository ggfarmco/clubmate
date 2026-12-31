package main

import (
	"context"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/editors/internal/launch"
	"clubmate/plugins/editors/internal/links"
)

type unsavedArgs struct {
	Session string `json:"session"`
	Nvim    bool   `json:"nvim"`
}

type leaveArgs struct {
	Path     string `json:"path"`
	Force    bool   `json:"force"`
	Released bool   `json:"released"`
}

func (a *app) unsavedCommand(ctx context.Context, cmd pluginsdk.CommandRun) (any, bool, error) {
	switch cmd.ID {
	case cmdid.EditorsUnsaved:
		return handled(cmd, func(args unsavedArgs) (any, error) {
			return a.links.Unsaved(ctx, links.AtRisk{Workspace: cmd.WorkspaceID, Terminals: []links.AtRiskTerminal{{Session: args.Session, Nvim: args.Nvim}}}), nil
		})
	case cmdid.EditorsLeaveWorktree:
		return handled(cmd, func(args leaveArgs) (any, error) {
			return nil, a.launch.LeaveWorktree(ctx, launch.Leave{Workspace: cmd.WorkspaceID, Path: args.Path, Force: args.Force, Released: args.Released})
		})
	}
	return nil, false, nil
}
