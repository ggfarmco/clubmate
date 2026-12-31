package main

import (
	"context"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
)

func (a *app) linkedCommand(_ context.Context, cmd pluginsdk.CommandRun) (any, bool, error) {
	if cmd.ID != cmdid.EditorsLinked {
		return nil, false, nil
	}
	return handled(cmd, func(struct{}) (any, error) { return a.links.Linked(cmd.WorkspaceID), nil })
}

func (a *app) linkedChanged(ctx context.Context, h *pluginsdk.Host) {
	_, err := h.Publish(ctx, cmdid.EditorsLinked, struct{}{})
	pluginsdk.LogError("editors", "publish the connected editors", err)
	a.rootChanged(ctx)
}
