package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/editors/internal/launch"
	"clubmate/plugins/editors/internal/links"
	"clubmate/plugins/editors/internal/reviews"
)

const (
	pluginChangedTopic = "plugin.changed"
	refreshTimeout     = 10 * time.Second
)

var errUnknownCommand = errors.New("unknown command")

type app struct {
	links   *links.Service
	launch  *launch.Service
	reviews *reviews.Service
}

type commandGroup func(ctx context.Context, cmd pluginsdk.CommandRun) (out any, ok bool, err error)

func main() {
	a := &app{}
	pluginsdk.Main(pluginsdk.Plugin{Init: a.init, UIEvent: a.uiEvent, BusEvent: a.busEvent, FSChanged: a.fsChanged, Command: a.command})
}

func (a *app) init(ctx context.Context, h *pluginsdk.Host) error {
	a.reviews = reviews.New()
	a.links = links.New(linkPorts(h, a.reviews))
	editor := hosted{h: h, links: a.links}
	a.launch = launch.New(launchPorts(h, a.links, editor))
	a.reviews.Connect(reviewPorts(h, a.links, a.launch, editor))
	if err := a.startReviews(ctx, h); err != nil {
		return err
	}
	go pluginsdk.Every(ctx, links.SweepEvery, a.links.Sweep)
	if _, err := h.Subscribe(ctx, pluginChangedTopic, 0); err != nil {
		return err
	}
	go func() {
		a.refresh(ctx)
		pluginsdk.Every(ctx, launch.CheckEvery, func() { a.refresh(ctx) })
	}()
	return nil
}

func (a *app) uiEvent(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) (any, error) {
	if ev.Slot == reviewSlot {
		return nil, a.reviews.UIEvent(ctx, ev)
	}
	return a.settingsEvent(ctx, h, ev)
}

func (a *app) fsChanged(_ context.Context, _ *pluginsdk.Host, ev pluginsdk.FSChange) {
	a.reviews.FSChanged(ev)
}

func (a *app) busEvent(ctx context.Context, _ *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	if a.reviewEvent(ctx, ev) {
		return
	}
	var plugin struct {
		ID string `json:"id"`
	}
	if ev.Topic == pluginChangedTopic && json.Unmarshal(ev.Payload, &plugin) == nil && plugin.ID == nvimSection {
		a.refresh(ctx)
	}
}

func (a *app) refresh(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, refreshTimeout)
	defer cancel()
	pluginsdk.LogError("editors", "refresh the settings", a.launch.Refresh(ctx))
}

func (a *app) command(ctx context.Context, _ *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	for _, run := range []commandGroup{a.linkCommand, a.openCommand, a.launchCommand, a.reviewCommand} {
		if out, ok, err := run(ctx, cmd); ok || err != nil {
			return out, err
		}
	}
	return nil, fmt.Errorf("%w: %s", errUnknownCommand, cmd.ID)
}
