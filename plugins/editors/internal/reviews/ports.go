package reviews

import (
	"context"
	"encoding/json"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/editors/internal/launch"
	"clubmate/plugins/editors/internal/links"
	"clubmate/plugins/internal/editorapi"
)

type Ports struct {
	Linked Linked
	Hosted Hosted
	Tools  Tools
	Host   Host
	Watch  Watch
	Nrev   string
}

type Linked interface {
	Find(root, capability, name string) (links.Link, bool)
	At(instance string) (links.Link, bool)
	Call(ctx context.Context, link links.Link, method string, params, result any) error
	Reload(ctx context.Context, workspace, root string) error
	Present(instance string) (open []contract.EditorReview, known bool)
}

type Hosted interface {
	On(ctx context.Context) (bool, error)
	Link(ctx context.Context, workspace, worktree string) (links.Link, error)
	Reveal(ctx context.Context, link links.Link) error
}

type Tools interface {
	State(ctx context.Context) (editorapi.State, error)
	StartReview(ctx context.Context, in launch.ReviewStart) (launch.Started, error)
	ReviewArgv(ctx context.Context, in launch.ReviewStart) (argv []string, now launch.Started, err error)
	ReviewTerminals(ctx context.Context, workspace string) (runs map[string]bool, err error)
	CloseReview(ctx context.Context, workspace, terminal string) error
}

type Host interface {
	Store
	Screen
	Own(reason string) context.Context
	StorageDeletePrefix(ctx context.Context, prefix string) error
	Publish(ctx context.Context, topic string, payload any) (pluginsdk.Event, error)
	RunCommand(ctx context.Context, id, workspaceID string, args, out any) error
	ClientScreens(ctx context.Context, device string) ([]contract.ClientScreen, error)
}

type Watch interface {
	Follow(ctx context.Context, workspace string) error
	Drop(ctx context.Context, workspace string) error
}

type Import struct {
	Workspace string
	Who       launch.Who
	Reviews   map[string]json.RawMessage
}
