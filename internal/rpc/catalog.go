package rpc

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"clubmate/pkg/contract"
)

// The catalog of a person who is not the owner differs in each workspace. With none it holds what needs only access to something here.
type catalogParams struct {
	IfTag     *string `json:"ifTag"`
	Workspace string  `json:"workspace"`
	// Failed asks for the commands of a plugin that crashed for good too: one who runs a command by name hears why it cannot run.
	Failed bool `json:"failed"`
}

type catalogReply struct {
	Tag   string          `json:"tag"`
	Items json.RawMessage `json:"items,omitempty"`
}

// Validate the current list, including changes while the device was away.
// A tag never grants access and the core keeps no per-device history.
func catalogMethod[T any](s *Server, list func(ctx context.Context, p catalogParams) ([]T, error)) handlerFunc {
	return method(func(ctx context.Context, p catalogParams) (any, error) {
		if l := lineFrom(ctx); p.Workspace != "" && l != nil && !s.seesWorkspace(l.who().Person, p.Workspace) {
			return nil, errNoWorkspace
		}
		items, err := list(ctx, p)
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
func (s *Server) inCatalog(ctx context.Context, workspaceID, scope, right string, on *contract.On) bool {
	return !fromFar(ctx) || right != "" && s.offers(lineFrom(ctx).who(), workspaceID, scope, right, on)
}
