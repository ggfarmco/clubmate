package dayretro

import (
	"context"
	"time"

	"clubmate/plugins/factory/internal/council"
	"clubmate/plugins/internal/memoryapi"
)

type Storage interface {
	council.Storage
	StorageList(ctx context.Context, prefix string) ([]string, error)
}

type Sessions interface {
	Start(ctx context.Context, ws string, d Day, job string, s council.Seat) error
	Remind(ctx context.Context, ws string, d Day, job string, s council.Seat, ask string) error
}

type Notes interface {
	Read(ctx context.Context, ws string, agents []string) (map[string][]memoryapi.Note, error)
	Change(ctx context.Context, ws string, agents []string, opID string, limit time.Duration, fn func(notes map[string][]memoryapi.Note) (meta string, err error)) (meta string, err error)
}

type Backlog interface {
	Find(ctx context.Context, ws, mark string) (task int, err error)
	Add(ctx context.Context, ws, title, text string) (task int, err error)
}
