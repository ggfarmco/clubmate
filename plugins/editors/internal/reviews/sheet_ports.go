package reviews

import (
	"context"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/factoryapi"
)

type sendPorts struct {
	Records  *records
	Editor   Editor
	Comments Comments
	Agents   Agents
	Factory  Factory
	Store    Store
	Screen   Screen
	Branch   func(ctx context.Context, worktree string) string
	Now      func() time.Time
	Nrev     string
}

type Editor interface {
	About(ctx context.Context, id string, about About) error
}

type Comments interface {
	List(ctx context.Context, worktree string) ([]editorapi.ReviewComment, error)
	MarkSent(ctx context.Context, worktree string, sent []sentComment, to string) error
}

type Agents interface {
	Sessions(ctx context.Context, workspace string) ([]agentsapi.Session, error)
	SendToSession(ctx context.Context, workspace string, args editorapi.SendReviewArgs) (editorapi.SendReviewResult, error)
}

type Factory interface {
	ReviewCard(ctx context.Context, workspace string, args editorapi.ReviewCardArgs) (editorapi.ReviewCard, error)
	SendToCard(ctx context.Context, workspace string, args factoryapi.SendReviewArgs) error
}

type Store interface {
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageDelete(ctx context.Context, key string) error
	StorageList(ctx context.Context, prefix string) ([]string, error)
}

type Screen interface {
	Invalidate(ctx context.Context, workspace, route string, params sdui.Params) error
	OpenPlace(ctx context.Context, p contract.ClientOpenParams) (contract.ClientOpenResult, error)
}

type Routes interface {
	Route(route string, fn pluginsdk.ScreenFunc)
	On(route, action string, fn pluginsdk.ActionFunc)
}

type commands struct {
	host Host
}

func (c commands) Sessions(ctx context.Context, workspace string) ([]agentsapi.Session, error) {
	var list []agentsapi.Session
	err := c.host.RunCommand(ctx, cmdid.AgentsSessions, workspace, map[string]string{}, &list)
	return list, err
}

func (c commands) SendToSession(ctx context.Context, workspace string, args editorapi.SendReviewArgs) (editorapi.SendReviewResult, error) {
	var res editorapi.SendReviewResult
	err := c.host.RunCommand(ctx, cmdid.AgentsSendReview, workspace, args, &res)
	return res, err
}

func (c commands) ReviewCard(ctx context.Context, workspace string, args editorapi.ReviewCardArgs) (editorapi.ReviewCard, error) {
	var card editorapi.ReviewCard
	err := c.host.RunCommand(ctx, cmdid.FactoryReviewCard, workspace, args, &card)
	return card, err
}

func (c commands) SendToCard(ctx context.Context, workspace string, args factoryapi.SendReviewArgs) error {
	return c.host.RunCommand(ctx, cmdid.FactoryReviewSend, workspace, args, nil)
}
