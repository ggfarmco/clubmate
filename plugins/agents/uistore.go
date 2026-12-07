package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"
)

const uiStoreTimeout = 10 * time.Second

type storageHost interface {
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
}

type uiStore struct {
	host    storageHost
	mu      sync.Mutex
	order   []string
	pending map[string]json.RawMessage
	idle    chan struct{}
}

func newUIStore(h storageHost) *uiStore {
	return &uiStore{host: h, pending: map[string]json.RawMessage{}}
}

func (a *app) saved() *uiStore {
	a.savedOnce.Do(func() { a.savedUI = newUIStore(a.host) })
	return a.savedUI
}

func (s *uiStore) set(key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending[key] = raw
	if !slices.Contains(s.order, key) {
		s.order = append(s.order, key)
	}
	if s.idle == nil {
		s.idle = make(chan struct{})
		go s.drain()
	}
	return nil
}

func (s *uiStore) get(ctx context.Context, key string, out any) (bool, error) {
	s.mu.Lock()
	raw, ok := s.pending[key]
	s.mu.Unlock()
	if ok {
		return true, json.Unmarshal(raw, out)
	}
	return s.host.StorageGet(ctx, key, out)
}

func (s *uiStore) flush(ctx context.Context) error {
	s.mu.Lock()
	idle := s.idle
	s.mu.Unlock()
	if idle == nil {
		return nil
	}
	select {
	case <-idle:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *uiStore) drain() {
	for {
		s.mu.Lock()
		if len(s.order) == 0 {
			close(s.idle)
			s.idle = nil
			s.mu.Unlock()
			return
		}
		key := s.order[0]
		s.order = s.order[1:]
		raw := s.pending[key]
		s.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), uiStoreTimeout)
		err := s.host.StorageSet(ctx, key, raw)
		cancel()
		if err != nil {
			fmt.Fprintln(os.Stderr, "agents: save ui state", key+":", err)
		}
		s.mu.Lock()
		if !slices.Contains(s.order, key) {
			delete(s.pending, key)
		}
		s.mu.Unlock()
	}
}
