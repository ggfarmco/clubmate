package main

import (
	"context"
	"encoding/json"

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
	gitChangedTopic = "git.changed"
)

var reviewTopics = []string{gitChangedTopic, contract.TopicWorkspaceUpdated, contract.TopicWorkspaceDeleted, cmdid.TerminalsInstances}

type reviewArgs struct {
	Review string `json:"review"`
}

type watchDesk struct {
	h     *pluginsdk.Host
	heads *editorroot.Heads
}

func reviewPorts(h *pluginsdk.Host, linked *links.Service, tools *launch.Service) reviews.Ports {
	return reviews.Ports{
		Linked: linked, Tools: tools, Host: h,
		Watch: watchDesk{h: h, heads: editorroot.NewHeads()},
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
	go pluginsdk.Every(ctx, reviews.SweepEvery, func() { a.reviews.Sweep(ctx) })
	go pluginsdk.Every(ctx, reviews.ToolEvery, a.reviews.CheckRunning)
	go a.reviews.WatchDisk(ctx)
	return nil
}

func (a *app) reviewEvent(ctx context.Context, ev pluginsdk.Event) {
	var at struct {
		Workspace string `json:"workspace"`
	}
	if err := json.Unmarshal(ev.Payload, &at); err != nil {
		return
	}
	switch ev.Topic {
	case contract.TopicWorkspaceUpdated:
		a.reviews.Follow(at.Workspace)
	case contract.TopicWorkspaceDeleted:
		a.reviews.WorkspaceGone(ctx, at.Workspace)
	case cmdid.TerminalsInstances:
		a.reviews.CheckTools()
	case gitChangedTopic:
		go a.reviews.Sweep(ctx)
	}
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
	case cmdid.EditorsReviewFront:
		return handled(cmd, func(struct{}) (any, error) { return a.reviews.Fronts(cmd.WorkspaceID), nil })
	case cmdid.EditorsReviewLayout:
		return handled(cmd, func(args reviews.Layout) (any, error) {
			args.Workspace = cmd.WorkspaceID
			return nil, a.reviews.SetLayout(ctx, args, whoOf(cmd))
		})
	case cmdid.EditorsReviewSendOpen:
		return handled(cmd, func(args reviewArgs) (any, error) {
			return nil, a.reviews.OpenSend(ctx, cmd.WorkspaceID, args.Review, whoOf(cmd))
		})
	}
	return nil, false, nil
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
