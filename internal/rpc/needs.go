package rpc

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/pkg/contract"
)

type needsParams struct {
	WorkspaceID string `json:"workspaceId"`
}

type uiNeedsSetParams struct {
	WorkspaceID string `json:"workspaceId"`
	Section     string `json:"section"`
	Count       int    `json:"count"`
}

type sectionNeeds struct {
	conn  *jsonrpc2.Conn
	count int
}

func (s *Server) needsMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"ui.needs.set": method(func(ctx context.Context, p uiNeedsSetParams) (empty, error) {
			caller := CallerFrom(ctx)
			if !caller.IsPlugin() {
				return empty{}, invalidParams("ui.needs.set requires a plugin caller")
			}
			if p.Count < 0 {
				return empty{}, invalidParams("count must not be negative")
			}
			u, err := s.uiState()
			if err != nil {
				return empty{}, err
			}
			if owner, ok := u.sections.Owner(p.Section); !ok || owner != caller.PluginID {
				return empty{}, invalidParams(fmt.Sprintf("section %q is not owned by plugin %q", p.Section, caller.PluginID))
			}
			if err := s.requireWorkspace(ctx, p.WorkspaceID); err != nil {
				return empty{}, err
			}
			s.setNeeds(connFrom(ctx), p.WorkspaceID, p.Section, p.Count)
			return empty{}, nil
		}),
		"ui.needs.get": method(func(ctx context.Context, p needsParams) (map[string]int, error) {
			if err := s.requireWorkspace(ctx, p.WorkspaceID); err != nil {
				return nil, err
			}
			return s.sectionNeeds(p.WorkspaceID), nil
		}),
	}
}

func (s *Server) setNeeds(conn *jsonrpc2.Conn, workspaceID, section string, count int) {
	s.needsMu.Lock()
	if s.needs == nil {
		s.needs = map[string]map[string]sectionNeeds{}
	}
	if s.needs[workspaceID] == nil {
		s.needs[workspaceID] = map[string]sectionNeeds{}
	}
	if old := s.needs[workspaceID][section]; old.count == count && (count == 0 || old.conn == conn) {
		s.needsMu.Unlock()
		return
	}
	if count == 0 {
		delete(s.needs[workspaceID], section)
	} else {
		s.needs[workspaceID][section] = sectionNeeds{conn: conn, count: count}
	}
	s.needsMu.Unlock()
	s.publishNeeds(workspaceID, section, count)
}

func (s *Server) sectionNeeds(workspaceID string) map[string]int {
	s.needsMu.Lock()
	defer s.needsMu.Unlock()
	out := map[string]int{}
	for section, n := range s.needs[workspaceID] {
		out[section] = n.count
	}
	return out
}

func (s *Server) dropNeeds(conn *jsonrpc2.Conn) {
	type gone struct{ workspace, section string }
	s.needsMu.Lock()
	var dropped []gone
	for workspaceID, sections := range s.needs {
		for section, n := range sections {
			if n.conn == conn {
				dropped = append(dropped, gone{workspaceID, section})
				delete(sections, section)
			}
		}
	}
	s.needsMu.Unlock()
	slices.SortFunc(dropped, func(a, b gone) int {
		return cmp.Or(cmp.Compare(a.workspace, b.workspace), cmp.Compare(a.section, b.section))
	})
	for _, g := range dropped {
		s.publishNeeds(g.workspace, g.section, 0)
	}
}

func (s *Server) publishNeeds(workspaceID, section string, count int) {
	if s.bus == nil {
		return
	}
	raw, err := json.Marshal(map[string]any{"workspace": workspaceID, "section": section, "count": count})
	if err != nil {
		s.logger.Error("marshal needs event", "err", err)
		return
	}
	if _, err := s.bus.Publish(context.Background(), contract.TopicUINeeds, coreSource, raw); err != nil {
		s.logger.Error("publish needs event", "err", err)
	}
}
