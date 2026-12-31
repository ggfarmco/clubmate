package launch

import (
	"context"
	"time"

	"clubmate/pkg/contract"
	"clubmate/plugins/editors/internal/links"
)

type Ports struct {
	Linked     Linked
	Terminals  Terminals
	Programs   Programs
	Store      Store
	Offers     Offers
	Workspaces Workspaces
	Agents     Agents
	Client     string

	NeovimWasOff func(ctx context.Context) (bool, error)
	RootMoved    func(ctx context.Context, workspace, folder string) error

	Notify  func(ctx context.Context, n contract.Notification) error
	Changed func(ctx context.Context) error
}

type Linked interface {
	Find(root, capability, name string) (links.Link, bool)
	Nvim(workspace, root, capability string) (links.Link, bool)
	Await(ctx context.Context, session, capability string) (links.Link, error)
	Linked(workspace string) links.Terminals
	Unsettled(now time.Time) time.Duration
	LastUsed(workspace string) (links.Link, bool)
	Unsaved(ctx context.Context, risk links.AtRisk) links.Unsaved
	GuardSwitch(ctx context.Context, risk links.AtRisk) error
	Call(ctx context.Context, link links.Link, method string, params, result any) error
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
	Version(ctx context.Context, path string) (string, error)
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
	All(ctx context.Context) ([]contract.Workspace, error)
	Get(ctx context.Context, workspace string) (contract.Workspace, error)
	Given(ctx context.Context, workspace, root string) (string, error)
	Locate(ctx context.Context, workspace, path string) (root string, err error)
	Show(ctx context.Context, workspace string) error
}

type Agents interface {
	Ask(ctx context.Context, workspace, title, prompt string) error
}
