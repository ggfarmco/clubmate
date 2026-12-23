package hub

import (
	"context"

	"clubmate/pkg/pluginsdk"
)

type Host interface {
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	GetWorkspace(ctx context.Context, id string) (pluginsdk.Workspace, error)
}
