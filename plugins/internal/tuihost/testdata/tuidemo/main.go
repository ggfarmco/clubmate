package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/tuihost"
)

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
		Name:     "Demo",
		Title:    "demo",
		MainSlot: "tuidemo.main",
		Launch: func(context.Context, *demo) (tuihost.Launch, error) {
			return tuihost.BaseLaunch("", "cat")
		},
		Attach: func(_ context.Context, _ *pluginsdk.Host, e *demo, _ string) (conn, error) {
			return conn{root: e.Root}, nil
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
			_, err := host.UIEvent(ctx, h, ev)
			return nil, err
		},
		Command: func(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
			res, _, err := host.Command(ctx, h, strings.TrimPrefix(cmd.ID, h.PluginID()+"."), cmd)
			return res, err
		},
	})
}
