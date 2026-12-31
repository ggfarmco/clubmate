package main

import (
	"context"
	"strings"
	"sync"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

func failureOf(s agentsapi.Session) string {
	if s.Status != sessionError {
		return ""
	}
	if s.Failure != nil {
		if _, detail, ok := strings.Cut(s.Failure.Badge, " · "); ok {
			return detail
		}
	}
	return sessionError
}

// readerKey keeps the list of a guest apart: it has only what their rights let them see. The owner, the agents and the plugin share one.
func readerKey(ctx context.Context) string {
	person := pluginsdk.AskedBy(ctx)
	if person == "" {
		return ""
	}
	by, _ := pluginsdk.SubjectFrom(ctx)
	return person + " " + strings.Join(by.Rights, " ")
}

type sessions struct {
	h  *pluginsdk.Host
	mu sync.Mutex
	// cache is by workspace and by readerKey.
	cache map[string]map[string]map[string]agentsapi.Session
	gen   map[string]int
	epoch int
}

func (s *sessions) lookup(ctx context.Context, workspaceID string) (map[string]agentsapi.Session, bool) {
	s.mu.Lock()
	m, ok := s.cache[workspaceID][readerKey(ctx)]
	s.mu.Unlock()
	if ok {
		return m, true
	}
	return s.fetch(ctx, workspaceID)
}

func (s *sessions) fetch(ctx context.Context, workspaceID string) (map[string]agentsapi.Session, bool) {
	s.mu.Lock()
	gen, epoch := s.gen[workspaceID], s.epoch
	s.mu.Unlock()

	var list []agentsapi.Session
	if err := s.h.RunCommand(ctx, cmdid.AgentsSessions, workspaceID, struct{}{}, &list); err != nil {
		return nil, false
	}
	m := make(map[string]agentsapi.Session, len(list))
	for _, a := range list {
		m[a.ID] = a
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gen[workspaceID] == gen && s.epoch == epoch {
		if s.cache == nil {
			s.cache = map[string]map[string]map[string]agentsapi.Session{}
		}
		if s.cache[workspaceID] == nil {
			s.cache[workspaceID] = map[string]map[string]agentsapi.Session{}
		}
		s.cache[workspaceID][readerKey(ctx)] = m
	}
	return m, true
}

func (s *sessions) invalidate(workspaceID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gen == nil {
		s.gen = map[string]int{}
	}
	s.gen[workspaceID]++
	delete(s.cache, workspaceID)
}

func (s *sessions) invalidateAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.epoch++
	s.cache = nil
}

func (s *sessions) drop(workspaceID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.cache, workspaceID)
	delete(s.gen, workspaceID)
}

func (s *sessions) stale(ctx context.Context, workspaceID, owner string) bool {
	if !strings.HasPrefix(owner, sessionPfx) {
		return false
	}
	m, ok := s.lookup(ctx, workspaceID)
	if !ok {
		return false
	}
	if _, found := m[owner]; !found {
		if m, ok = s.fetch(ctx, workspaceID); !ok {
			return false
		}
	}
	a, found := m[owner]
	return !found || a.Closed()
}

func (s *sessions) ancestor(ctx context.Context, workspaceID, ancestor, owner string) bool {
	m, ok := s.lookup(ctx, workspaceID)
	if !ok {
		return false
	}
	seen := map[string]bool{}
	for id := m[owner].ParentSession; id != "" && !seen[id]; id = m[id].ParentSession {
		if id == ancestor {
			return true
		}
		seen[id] = true
	}
	return false
}

func (s *sessions) all(ctx context.Context, workspaceID string) (map[string]agentsapi.Session, bool) {
	return s.lookup(ctx, workspaceID)
}

func (s *sessions) session(ctx context.Context, workspaceID, id string) (agentsapi.Session, bool) {
	m, ok := s.lookup(ctx, workspaceID)
	if !ok {
		return agentsapi.Session{}, false
	}
	a, found := m[id]
	return a, found
}

func (s *sessions) maybeSession(ctx context.Context, workspaceID, id string) bool {
	m, ok := s.lookup(ctx, workspaceID)
	if !ok {
		return true
	}
	_, found := m[id]
	return found
}
