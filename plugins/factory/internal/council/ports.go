package council

import (
	"context"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

type Storage interface {
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageDeletePrefix(ctx context.Context, prefix string) error
}

type Ref struct {
	Workspace string
	ID        string
	Council   string
}

type Owner interface {
	Read(ref Ref) (Council, bool)
	Edit(ctx context.Context, ref Ref, fn func(c *Council) error) error
	Start(ctx context.Context, ref Ref, s Seat) error
	Remind(ctx context.Context, ref Ref, s Seat, ask string) error
	Free(ref Ref, c Council, s Seat) Room
	Move(ref Ref, c Council, s Seat) bool
}

type Launch func(ws, key string, run func(ctx context.Context) error)

type Room struct {
	Free bool
	Work Work
	Hold Hold
}

type Hold struct {
	Missing bool
	Limited bool
	Why     string
	Back    *time.Time
	Limit   *agentsapi.Limit
	Busy    []Busy
}
