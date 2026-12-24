package launch

import (
	"context"

	"clubmate/pkg/contract"
	"clubmate/plugins/editors/internal/links"
)

type Ports struct {
	Linked     Linked
	Hosted     Hosted
	Terminals  Terminals
	Programs   Programs
	Store      Store
	Offers     Offers
	Workspaces Workspaces
	Agents     Agents
	Changed    func(ctx context.Context, now Settings) error
}

type Linked interface {
	Find(root, capability, name string) (links.Link, bool)
	Call(ctx context.Context, link links.Link, method string, params, result any) error
}

type Hosted interface {
	On(ctx context.Context) (bool, error)
	Open(ctx context.Context, in Open) error
	Locations(ctx context.Context, in Locations) error
}

type Terminals interface {
	On(ctx context.Context) (bool, error)
	Hold() (path string, ok bool)
	New(ctx context.Context, t Terminal) (id string, err error)
	Close(ctx context.Context, workspace, id string) error
	Rename(ctx context.Context, workspace, id, title string) error
	Instances(ctx context.Context, workspace string) ([]contract.TerminalInstance, error)
	Show(ctx context.Context, workspace, id string) error
}

type Programs interface {
	App(bundle string) (path string, ok bool)
	Find(name string) (path string, ok bool)
	InApp(name string) (path string, ok bool)
	Start(ctx context.Context, r Run) (Ended, error)
}

type Store interface {
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageDelete(ctx context.Context, key string) error
	StorageList(ctx context.Context, prefix string) ([]string, error)
}

type Offers interface {
	Post(ctx context.Context, workspace string, r contract.OfferRequest) error
}

type Workspaces interface {
	Folders(ctx context.Context, workspace string) ([]string, error)
	AgentWorktree(ctx context.Context, workspace, session string) (string, error)
	Shown(ctx context.Context, workspace string) (root string, err error)
	Locate(ctx context.Context, workspace, path string) (root string, err error)
	Front(ctx context.Context) (workspace string, ok bool)
}

type Agents interface {
	Ask(ctx context.Context, workspace, title, prompt string) error
}
