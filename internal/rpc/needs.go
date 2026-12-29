package rpc

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/notify"
	"clubmate/pkg/contract"
)

type needsParams struct {
	WorkspaceID string `json:"workspaceId"`
}

type uiNeedsSetParams struct {
	WorkspaceID string `json:"workspaceId"`
	Section     string `json:"section"`
	Count       int    `json:"count"`
	To          string `json:"to"`
}

type sectionNeeds struct {
	conn  *jsonrpc2.Conn
	count int
}

// needsKey names one count: what a section asks of one person in one workspace.
type needsKey struct{ workspace, section, person string }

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
			s.setNeeds(connFrom(ctx), needsKey{p.WorkspaceID, p.Section, notify.Person(p.To)}, p.Count)
			return empty{}, nil
		}),
		"ui.needs.get": method(func(ctx context.Context, p needsParams) (map[string]int, error) {
			if err := s.requireWorkspace(ctx, p.WorkspaceID); err != nil {
				return nil, err
			}
			person := contract.PersonOwner
			if l := lineFrom(ctx); l != nil {
				person = l.who().Person
			}
			return s.sectionNeeds(p.WorkspaceID, person), nil
		}),
	}
}

func (s *Server) setNeeds(conn *jsonrpc2.Conn, key needsKey, count int) {
	s.needsMu.Lock()
	if s.needs == nil {
		s.needs = map[needsKey]sectionNeeds{}
	}
	if old := s.needs[key]; old.count == count && (count == 0 || old.conn == conn) {
		s.needsMu.Unlock()
		return
	}
	if count == 0 {
		delete(s.needs, key)
	} else {
		s.needs[key] = sectionNeeds{conn: conn, count: count}
	}
	s.needsMu.Unlock()
	s.publishNeeds(key, count)
}

func (s *Server) sectionNeeds(workspaceID, person string) map[string]int {
	s.needsMu.Lock()
	defer s.needsMu.Unlock()
	out := map[string]int{}
	for key, n := range s.needs {
		if key.workspace == workspaceID && key.person == person {
			out[key.section] = n.count
		}
	}
	return out
}

func (s *Server) dropNeeds(conn *jsonrpc2.Conn) {
	s.needsMu.Lock()
	var dropped []needsKey
	for key, n := range s.needs {
		if n.conn == conn {
			dropped = append(dropped, key)
			delete(s.needs, key)
		}
	}
	s.needsMu.Unlock()
	slices.SortFunc(dropped, func(a, b needsKey) int {
		return cmp.Or(cmp.Compare(a.workspace, b.workspace), cmp.Compare(a.section, b.section), cmp.Compare(a.person, b.person))
	})
	for _, key := range dropped {
		s.publishNeeds(key, 0)
	}
}

func (s *Server) publishNeeds(key needsKey, count int) {
	if s.bus == nil {
		return
	}
	event := map[string]any{"workspace": key.workspace, "section": key.section, "count": count}
	if key.person != contract.PersonOwner {
		event["to"] = key.person
	}
	raw, err := json.Marshal(event)
	if err != nil {
		s.logger.Error("marshal needs event", "err", err)
		return
	}
	if _, err := s.bus.Publish(context.Background(), contract.TopicUINeeds, coreSource, raw); err != nil {
		s.logger.Error("publish needs event", "err", err)
	}
}
