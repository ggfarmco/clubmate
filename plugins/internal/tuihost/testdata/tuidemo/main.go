package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/tuihost"
)

const route = "tuidemo.pane"

type conn struct{ root string }

func (conn) Close() {}

func (conn) Alive() bool { return true }

func (c conn) Modified() ([]string, error) {
	raw, err := os.ReadFile(filepath.Join(c.root, ".unsaved"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Fields(string(raw)) {
		names = append(names, filepath.Join(c.root, line))
	}
	return names, nil
}

type demo = tuihost.Instance[conn, struct{}]

func main() {
	host := tuihost.New(tuihost.Spec[conn, struct{}]{
		Name:  "Demo",
		Title: "demo",
		Route: route,
		Launch: func(context.Context, *demo) (tuihost.Launch, error) {
			return tuihost.BaseLaunch("", "cat")
		},
		Attach: func(_ context.Context, _ *pluginsdk.Host, e *demo, _ string) (conn, error) {
			return conn{root: e.Root}, nil
		},
	})
	pluginsdk.Main(pluginsdk.Plugin{
		Init: func(ctx context.Context, h *pluginsdk.Host) error {
			h.Route(route, func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
				view, _, err := host.View(ctx, h, r.WorkspaceID, r.Params["root"])
				return sdui.Screen{Tree: view, Meta: sdui.ScreenMeta{Title: "Demo"}}, err
			})
			h.On(route, tuihost.StartAction, func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
				_, err := host.Start(ctx, h, ev.WorkspaceID, ev.Params["root"])
				return sdui.Result{}, err
			})
			h.On(route, tuihost.RestartAction, func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
				return sdui.Result{}, host.Restart(ctx, h, ev.WorkspaceID, ev.Params["root"], false)
			})
			ready, err := h.Publish(ctx, h.PluginID()+".ready", nil)
			if err != nil {
				return err
			}
			return host.Init(ctx, h, ready.Seq)
		},
		BusEvent: func(ctx context.Context, h *pluginsdk.Host, _ string, ev pluginsdk.Event) {
			host.BusEvent(ctx, h, ev)
		},
		Command: func(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
			res, _, err := host.Command(ctx, h, strings.TrimPrefix(cmd.ID, h.PluginID()+"."), cmd)
			return res, err
		},
	})
}
