package rpc

import (
	"context"
	"strings"

	"clubmate/internal/core"
	"clubmate/internal/session"
	"clubmate/pkg/id"
)

type processRegisterParams struct {
	WorkspaceID string `json:"workspaceId"`
	PID         int    `json:"pid"`
	Label       string `json:"label"`
	Agent       bool   `json:"agent,omitempty"`
}

type processUnregisterParams struct {
	PID int `json:"pid"`
}

type processSessionsParams struct {
	PID      int      `json:"pid"`
	Sessions []string `json:"sessions"`
}

type processRootsParams struct {
	WorkspaceID string `json:"workspaceId"`
}

func (s *Server) processMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"process.register": method(func(ctx context.Context, p processRegisterParams) (core.ProcessRoot, error) {
			owner, err := pluginOwner(ctx, "process.register")
			if err != nil {
				return core.ProcessRoot{}, err
			}
			if err := requireID(workspacePrefix, p.WorkspaceID); err != nil {
				return core.ProcessRoot{}, err
			}
			return s.svc.RegisterProcess(ctx, owner, core.RegisterRequest(p))
		}),
		"process.unregister": method(func(ctx context.Context, p processUnregisterParams) (empty, error) {
			owner, err := pluginOwner(ctx, "process.unregister")
			if err != nil {
				return empty{}, err
			}
			s.svc.UnregisterProcess(owner, p.PID)
			return empty{}, nil
		}),
		"process.sessions": method(func(ctx context.Context, p processSessionsParams) (empty, error) {
			owner, err := pluginOwner(ctx, "process.sessions")
			if err != nil {
				return empty{}, err
			}
			for _, id := range p.Sessions {
				if !strings.HasPrefix(id, agentSessionPrefix) {
					return empty{}, invalidParams("sessions: want agent session ids (agt_…)")
				}
			}
			return empty{}, s.svc.SetRootSessions(owner, p.PID, p.Sessions)
		}),
		"process.roots": method(func(ctx context.Context, p processRootsParams) ([]core.ProcessRoot, error) {
			if err := optionalID(workspacePrefix, p.WorkspaceID); err != nil {
				return nil, err
			}
			return nonNil(s.svc.ProcessRoots(p.WorkspaceID)), nil
		}),
	}
}

func pluginOwner(ctx context.Context, name string) (core.RootOwner, error) {
	caller := CallerFrom(ctx)
	if !caller.IsPlugin() || caller.PID <= 1 {
		return core.RootOwner{}, invalidParams(name + " requires a plugin caller")
	}
	return caller.rootOwner(), nil
}

func (c Caller) rootOwner() core.RootOwner {
	return core.RootOwner{Plugin: c.PluginID, PID: c.PID}
}

func optionalGroupID(s string) error {
	if s == "" || id.Valid(core.RootIDPrefix, s) {
		return nil
	}
	return requireID(session.IDPrefix, s)
}
