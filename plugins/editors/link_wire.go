package main

import (
	"context"
	"path/filepath"

	"clubmate/internal/buildinfo"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/editors/internal/links"
)

func linkPorts(h *pluginsdk.Host, events links.Events, changed func(ctx context.Context)) links.Ports {
	return links.Ports{
		Events: events, Host: h, App: buildinfo.String(),
		Nrev: nrevPath(), Changed: changed,
	}
}

func nrevPath() string {
	return filepath.Join(pluginsdk.ResourcesDir(), "tools", "nrev")
}

func (a *app) linkCommand(ctx context.Context, cmd pluginsdk.CommandRun) (any, bool, error) {
	switch cmd.ID {
	case cmdid.EditorsLinkOpen:
		return handled(cmd, func(args contract.EditorLinkOpen) (any, error) { return a.links.Open(ctx, cmd.WorkspaceID, args) })
	case cmdid.EditorsLinkNext:
		return handled(cmd, func(args contract.EditorLinkNext) (any, error) { return a.links.Next(ctx, args) })
	case cmdid.EditorsLinkReply:
		return handled(cmd, func(args contract.EditorLinkReply) (any, error) { return nil, a.links.Reply(ctx, args) })
	case cmdid.EditorsLinkNotify:
		return handled(cmd, func(args contract.EditorLinkNotify) (any, error) {
			err := a.links.Notify(ctx, args)
			if err == nil && args.Method == contract.EditorActiveFile {
				a.rootChanged(ctx)
			}
			return nil, err
		})
	case cmdid.EditorsLinkClose:
		return handled(cmd, func(args contract.EditorLinkClose) (any, error) { return nil, a.links.Close(ctx, args) })
	}
	return nil, false, nil
}

func handled[T any](cmd pluginsdk.CommandRun, run func(args T) (any, error)) (any, bool, error) {
	var args T
	if err := cmd.DecodeNamed(&args); err != nil {
		return nil, true, err
	}
	out, err := run(args)
	return out, true, err
}
