package links

import (
	"context"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

type Ports struct {
	Events Events
	Host   Host
	App    string
	Nrev   string
	Shown  func(ctx context.Context, workspace string) (roots []string, err error)
}

type Host interface {
	ListWorkspaces(ctx context.Context) ([]pluginsdk.Workspace, error)
	Publish(ctx context.Context, topic string, payload any) (pluginsdk.Event, error)
}

type Events interface {
	Listed(link Link, open []contract.EditorReview, known bool)
	State(link Link, r contract.EditorReview)
	Gone(instance string)
	SendAsked(id string)
	Front(link Link)
}
