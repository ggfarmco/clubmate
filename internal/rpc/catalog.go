package rpc

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"clubmate/internal/access"
)

type catalogParams struct {
	IfTag *string `json:"ifTag"`
}

type catalogReply struct {
	Tag   string          `json:"tag"`
	Items json.RawMessage `json:"items,omitempty"`
}

// Validate the current list, including changes while the device was away.
// A tag never grants access and the core keeps no per-device history.
func catalogMethod[T any](list func(context.Context, empty) ([]T, error)) handlerFunc {
	return method(func(ctx context.Context, p catalogParams) (any, error) {
		items, err := list(ctx, empty{})
		if err != nil || p.IfTag == nil {
			return items, err
		}
		raw, err := json.Marshal(items)
		if err != nil {
			return nil, err
		}
		reply := catalogReply{Tag: fmt.Sprintf("%x", sha256.Sum256(raw))}
		if *p.IfTag != reply.Tag {
			reply.Items = raw
		}
		return reply, nil
	})
}

// Local-only commands and routes still describe capabilities of the Mac.
// The client uses their needs to explain where they can run.
func catalogRight(ctx context.Context, right string) bool {
	return !fromFar(ctx) || right != "" && access.Check(lineFrom(ctx).who(), right, nil) == nil
}
