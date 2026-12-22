package rpc

import (
	"context"
	"strings"

	"clubmate/internal/core"
	"clubmate/internal/session"
	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/pkg/lists"
)

func (s *Server) processMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"process.register": method(func(ctx context.Context, p contract.RegisterProcessParams) (core.ProcessRoot, error) {
			owner, err := pluginOwner(ctx, "process.register")
			if err != nil {
				return core.ProcessRoot{}, err
			}
			if err := requireID(workspacePrefix, p.WorkspaceID); err != nil {
				return core.ProcessRoot{}, err
			}
			return s.svc.RegisterProcess(ctx, owner, p)
		}),
		"process.unregister": method(func(ctx context.Context, p contract.PIDParams) (empty, error) {
			owner, err := pluginOwner(ctx, "process.unregister")
			if err != nil {
				return empty{}, err
			}
			s.svc.UnregisterProcess(owner, p.PID)
			return empty{}, nil
		}),
		"process.sessions": method(func(ctx context.Context, p contract.ProcessSessionsParams) (empty, error) {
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
		"process.roots": method(func(ctx context.Context, p contract.WorkspaceParams) ([]core.ProcessRoot, error) {
			if err := optionalID(workspacePrefix, p.WorkspaceID); err != nil {
				return nil, err
			}
			return lists.NonNil(s.svc.ProcessRoots(p.WorkspaceID)), nil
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
