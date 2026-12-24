package dossier

import "context"

type Ports struct {
	Storage storage
	Origins func(ctx context.Context, root string, paths []string) []Origin
}

type storage interface {
	StorageList(ctx context.Context, prefix string) ([]string, error)
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageDelete(ctx context.Context, key string) error
}
