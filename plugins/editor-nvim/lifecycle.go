package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/tuihost"
)

func (a *app) spec() tuihost.Spec[*client, nvimState] {
	return tuihost.Spec[*client, nvimState]{
		Name:     "Neovim",
		Pane:     "nvim",
		Title:    sessionTitle,
		MainSlot: mainSlot,
		OnDemand: true,
		Launch:   a.launchNvim,
		Owns:     ownedSocket,
		Attach:   a.attachNvim,
		OnEnsure: func(ctx context.Context, h *pluginsdk.Host, ws string) { a.syncReviews(ctx, h, ws) },
		OnAttach: func(h *pluginsdk.Host, e *editor, c *client) {
			go a.clearTabOnExit(h, e.ID, e.Root, c, c.conn)
			go a.adoptReviews(context.Background(), h, e.ID, e.Root, c)
			go a.applyTheme(c)
			go a.attachedShown(h, e, c)
		},
		Refresh:     a.scheduleStatus,
		OnReset:     func(e *editor) { e.X.clear() },
		OnWorkspace: a.watch,
		OnInstances: a.publishActivities,
		OnClosed:    a.publishClosed,

		CleanExitCloses: true,
	}
}

type closedEvent struct {
	Workspace string `json:"workspace"`
	Root      string `json:"root"`
	Activity  string `json:"activity"`
}

func (a *app) publishClosed(ctx context.Context, h *pluginsdk.Host, e *editor) {
	ev := closedEvent{Workspace: e.ID, Root: e.Root, Activity: contract.ActivityID(h.PluginID(), e.Root)}
	if _, err := h.Publish(context.WithoutCancel(ctx), closedTopic, ev); err != nil {
		logError("publish closed", err)
	}
}

func (a *app) launchNvim(_ context.Context, e *editor) (tuihost.Launch, error) {
	sock, err := socketPath(pluginsdk.RuntimeDir(), e.ID, e.Root)
	if err != nil {
		return tuihost.Launch{}, err
	}
	l, err := nvimLaunch()
	if err != nil {
		return tuihost.Launch{}, err
	}
	l.Args = append(l.Args, "--listen", sock)
	l.Addr = sock
	l.Prepare = func() error {
		if err := os.Remove(sock); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove stale socket: %w", err)
		}
		return nil
	}
	return l, nil
}

func (a *app) attachNvim(ctx context.Context, h *pluginsdk.Host, e *editor, sock string) (*client, error) {
	conn := &nvimConn{}
	c, err := connect(ctx, sock, func(ev nvimEvent) {
		ev.conn = conn
		a.nvimEvent(h, e, ev)
	})
	if err != nil {
		return nil, err
	}
	c.conn = conn
	return c, nil
}

func ownedSocket(s pluginsdk.Session, workspaceID, root string) (string, bool) {
	n := len(s.Command)
	if s.State != contract.SessionStateRunning || s.Cwd != root || n < 3 || s.Command[n-2] != "--listen" {
		return "", false
	}
	sock := s.Command[n-1]
	rt := pluginsdk.RuntimeDir()
	want, err := socketPath(rt, workspaceID, root)
	return sock, err == nil && sock == want || sock == legacySocketPath(rt, workspaceID)
}
