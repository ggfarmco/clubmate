package main

import (
	"context"
	"encoding/json"
	"slices"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/editors/internal/launch"
	"clubmate/plugins/editors/internal/links"
	"clubmate/plugins/editors/internal/reviews"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorroot"
)

const (
	reviewSlot      = nvimSection + ".review"
	gitChangedTopic = "git.changed"
)

var reviewTopics = []string{gitChangedTopic, contract.TopicUIScreen, contract.TopicWorkspaceUpdated, contract.TopicWorkspaceDeleted, cmdid.TerminalsInstances}

type importArgs struct {
	Reviews map[string]json.RawMessage `json:"reviews"`
}

type reviewDesk struct {
	h      *pluginsdk.Host
	editor hosted
}

type reviewArgs struct {
	Review string `json:"review"`
}

type watchDesk struct {
	h     *pluginsdk.Host
	heads *editorroot.Heads
}

func reviewPorts(h *pluginsdk.Host, linked *links.Service, tools *launch.Service, editor hosted) reviews.Ports {
	return reviews.Ports{
		Linked: linked, Hosted: reviewDesk{h: h, editor: editor}, Tools: tools, Host: h,
		Watch: watchDesk{h: h, heads: editorroot.NewHeads(func(string) bool { return false })},
		Nrev:  nrevPath(),
	}
}

func (a *app) startReviews(ctx context.Context, h *pluginsdk.Host) error {
	since, err := a.reviews.Start(ctx)
	if err != nil {
		return err
	}
	for _, topic := range reviewTopics {
		if _, err := h.Subscribe(ctx, topic, since); err != nil {
			return err
		}
	}
	present, err := h.Presence(ctx)
	if err != nil {
		return err
	}
	for _, id := range present {
		if screen, err := h.UIScreen(ctx, id); err == nil {
			a.reviews.Screen(id, screen.OnScreen)
		}
	}
	go pluginsdk.Every(ctx, reviews.SweepEvery, func() { a.reviews.Sweep(ctx) })
	go pluginsdk.Every(ctx, reviews.ToolEvery, a.reviews.CheckRunning)
	go a.reviews.WatchDisk(ctx)
	return nil
}

func (a *app) reviewEvent(ctx context.Context, ev pluginsdk.Event) bool {
	if !slices.Contains(reviewTopics, ev.Topic) {
		return false
	}
	var at struct {
		Workspace string   `json:"workspace"`
		OnScreen  []string `json:"onScreen"`
	}
	if err := json.Unmarshal(ev.Payload, &at); err != nil {
		return true
	}
	switch ev.Topic {
	case contract.TopicUIScreen:
		a.reviews.Screen(at.Workspace, at.OnScreen)
	case contract.TopicWorkspaceUpdated:
		a.reviews.Follow(at.Workspace)
	case contract.TopicWorkspaceDeleted:
		a.reviews.WorkspaceGone(ctx, at.Workspace)
	case cmdid.TerminalsInstances:
		a.reviews.CheckTools()
	case gitChangedTopic:
		go a.reviews.Sweep(ctx)
	}
	return true
}

func (a *app) reviewCommand(ctx context.Context, cmd pluginsdk.CommandRun) (any, bool, error) {
	switch cmd.ID {
	case cmdid.EditorsReview:
		return handled(cmd, func(args reviews.Ask) (any, error) {
			args.Workspace, args.Who = cmd.WorkspaceID, whoOf(cmd)
			return a.reviews.Ask(ctx, args)
		})
	case cmdid.EditorsReviewShow:
		return handled(cmd, func(args editorapi.ReviewShow) (any, error) {
			return nil, a.reviews.Show(ctx, reviews.Show{Workspace: cmd.WorkspaceID, Who: whoOf(cmd), Review: args})
		})
	case cmdid.EditorsDiffview:
		return handled(cmd, func(args reviews.Diff) (any, error) {
			args.Workspace, args.Who = cmd.WorkspaceID, whoOf(cmd)
			return nil, a.reviews.Diff(ctx, args)
		})
	case cmdid.EditorsReviewEnd:
		return handled(cmd, func(args contract.EditorReviewArgv) (any, error) {
			return nil, a.reviews.End(ctx, reviews.End{Workspace: cmd.WorkspaceID, Who: whoOf(cmd), ID: args.ID})
		})
	case cmdid.EditorsReviewProgress:
		return handled(cmd, func(args editorapi.ProgressArgs) (any, error) { return a.reviews.Progress(ctx, whoOf(cmd), args) })
	case cmdid.EditorsReviewArgv:
		return handled(cmd, func(args contract.EditorReviewArgv) (any, error) {
			return a.reviews.Argv(ctx, cmd.WorkspaceID, args, whoOf(cmd))
		})
	case cmdid.EditorsReviewsImport:
		return handled(cmd, func(args importArgs) (any, error) {
			return nil, a.reviews.Import(ctx, reviews.Import{Workspace: cmd.WorkspaceID, Who: whoOf(cmd), Reviews: args.Reviews})
		})
	case cmdid.EditorsReviewSendOpen:
		return handled(cmd, func(args reviewArgs) (any, error) {
			return nil, a.reviews.OpenSend(ctx, cmd.WorkspaceID, args.Review, whoOf(cmd))
		})
	}
	return nil, false, nil
}

func (d reviewDesk) Link(ctx context.Context, workspace, worktree string) (links.Link, error) {
	root, err := d.editor.rootOf(ctx, workspace, worktree)
	if err != nil {
		return links.Link{}, err
	}
	started, err := d.editor.start(ctx, workspace, root)
	if err != nil {
		return links.Link{}, err
	}
	return d.editor.connected(ctx, started.Session, contract.EditorCanReview)
}

func (d reviewDesk) On(ctx context.Context) (bool, error) {
	return d.editor.On(ctx)
}

func (d reviewDesk) Reveal(ctx context.Context, link links.Link) error {
	if link.Session == "" {
		return nil
	}
	var running []nvimStarted
	if err := d.h.RunCommand(ctx, cmdid.EditorNvimInstances, link.Workspace, struct{}{}, &running); err != nil {
		return err
	}
	i := slices.IndexFunc(running, func(n nvimStarted) bool { return n.Session == link.Session })
	if i < 0 {
		return nil
	}
	return d.editor.show(ctx, link.Workspace, running[i].Root)
}

func (d watchDesk) Follow(ctx context.Context, workspace string) error {
	p, err := d.h.GetWorkspace(ctx, workspace)
	if err != nil {
		return err
	}
	return d.heads.Watch(ctx, d.h, p)
}

func (d watchDesk) Drop(ctx context.Context, workspace string) error {
	return d.heads.Unwatch(ctx, d.h, workspace)
}
