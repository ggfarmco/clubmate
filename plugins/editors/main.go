package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/editors/internal/launch"
	"clubmate/plugins/editors/internal/links"
	"clubmate/plugins/editors/internal/reviews"
)

const refreshTimeout = 10 * time.Second

var errUnknownCommand = errors.New("unknown command")

type app struct {
	links   *links.Service
	launch  *launch.Service
	reviews *reviews.Service
}

type commandGroup func(ctx context.Context, cmd pluginsdk.CommandRun) (out any, ok bool, err error)

func main() {
	a := &app{}
	pluginsdk.Main(pluginsdk.Plugin{Init: a.init, BusEvent: a.busEvent, FSChanged: a.fsChanged, Command: a.command})
}

func (a *app) init(ctx context.Context, h *pluginsdk.Host) error {
	a.reviews = reviews.New()
	a.links = links.New(linkPorts(h, a.reviews, func(ctx context.Context) { a.linkedChanged(ctx, h) }))
	a.launch = launch.New(launchPorts(h, a.links))
	a.reviews.Connect(reviewPorts(h, a.links, a.launch))
	a.addRoutes(h)
	a.reviews.AddRoutes(h)
	if err := a.startReviews(ctx, h); err != nil {
		return err
	}
	go pluginsdk.Every(ctx, links.SweepEvery, a.links.Sweep)
	go a.links.Settle(ctx)
	go func() {
		a.refresh(ctx)
		a.tellOldSettings(ctx)
		pluginsdk.Every(ctx, launch.CheckEvery, func() { a.refresh(ctx) })
	}()
	return nil
}

func (a *app) fsChanged(_ context.Context, _ *pluginsdk.Host, ev pluginsdk.FSChange) {
	a.reviews.FSChanged(ev)
}

func (a *app) busEvent(ctx context.Context, _ *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	a.reviewEvent(ctx, ev)
}

func (a *app) refresh(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, refreshTimeout)
	defer cancel()
	pluginsdk.LogError("editors", "refresh the settings", a.launch.Refresh(ctx))
}

func (a *app) tellOldSettings(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, refreshTimeout)
	defer cancel()
	pluginsdk.LogError("editors", "tell where the old Neovim settings are", a.launch.TellOldSettings(ctx))
}

func (a *app) command(ctx context.Context, _ *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	for _, run := range []commandGroup{a.linkCommand, a.openCommand, a.launchCommand, a.reviewCommand, a.linkedCommand, a.unsavedCommand, a.worktreeCommand, a.codeRootCommand, a.finderCommand} {
		if out, ok, err := run(ctx, cmd); ok || err != nil {
			return out, err
		}
	}
	return nil, fmt.Errorf("%w: %s", errUnknownCommand, cmd.ID)
}
