package main

import (
	"context"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/editors/internal/launch"
)

type placeArgs struct {
	Path string `json:"path"`
	Root string `json:"root"`
}

func (a *app) finderCommand(ctx context.Context, cmd pluginsdk.CommandRun) (any, bool, error) {
	switch cmd.ID {
	case cmdid.EditorsReveal:
		return handled(cmd, func(args placeArgs) (any, error) {
			return nil, a.launch.RevealFile(ctx, cmd.WorkspaceID, launch.Spot(args))
		})
	case cmdid.EditorsTerminalHere:
		return handled(cmd, func(args placeArgs) (any, error) {
			return nil, a.launch.TerminalHere(ctx, cmd.WorkspaceID, launch.Spot(args), whoOf(cmd))
		})
	}
	return nil, false, nil
}
