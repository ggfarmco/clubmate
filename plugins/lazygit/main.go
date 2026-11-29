package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/tuihost"
)

const (
	mainSlot     = "lazygit.main"
	sessionTitle = "lazygit"
)

var (
	errUnknownAction  = errors.New("unknown action")
	errUnknownCommand = errors.New("unknown command")
)

type instance = tuihost.Instance[tuihost.NoConn, struct{}]

func main() {
	host := tuihost.New(tuihost.Spec[tuihost.NoConn, struct{}]{
		Name:     "lazygit",
		Title:    sessionTitle,
		MainSlot: mainSlot,
		Launch: func(context.Context, *instance) (tuihost.Launch, error) {
			return tuihost.BaseLaunch("", "lazygit")
		},
	})
	pluginsdk.Main(pluginsdk.Plugin{
		Init: func(ctx context.Context, h *pluginsdk.Host) error {
			ready, err := h.Publish(ctx, h.PluginID()+".ready", nil)
			if err != nil {
				return err
			}
			return host.Init(ctx, h, ready.Seq)
		},
		BusEvent: func(ctx context.Context, h *pluginsdk.Host, _ string, ev pluginsdk.Event) {
			host.BusEvent(ctx, h, ev)
		},
		UIEvent: func(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) (any, error) {
			if ok, err := host.UIEvent(ctx, h, ev); ok {
				return nil, err
			}
			return nil, fmt.Errorf("%w: %q", errUnknownAction, ev.Action)
		},
		Command: func(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
			if host.IsDeleted(cmd.WorkspaceID) {
				return nil, nil
			}
			res, ok, err := host.Command(ctx, h, strings.TrimPrefix(cmd.ID, h.PluginID()+"."), cmd)
			if !ok {
				return nil, fmt.Errorf("%w: %q", errUnknownCommand, cmd.ID)
			}
			return res, err
		},
	})
}
