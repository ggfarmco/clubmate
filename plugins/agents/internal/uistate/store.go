package uistate

import (
	"clubmate/pkg/pluginsdk"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"
)

const storeTimeout = 10 * time.Second

type Host interface {
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageDelete(ctx context.Context, key string) error
}

type Store struct {
	host    Host
	mu      sync.Mutex
	order   []string
	pending map[string]json.RawMessage
	idle    chan struct{}
}

func New(h Host) *Store {
	return &Store{host: h, pending: map[string]json.RawMessage{}}
}

func (s *Store) Set(key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.put(key, raw)
	return nil
}

func (s *Store) Delete(key string) {
	s.put(key, nil)
}

func (s *Store) put(key string, raw json.RawMessage) {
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
}

func (s *Store) Get(ctx context.Context, key string, out any) (bool, error) {
	s.mu.Lock()
	raw, ok := s.pending[key]
	s.mu.Unlock()
	if ok && raw == nil {
		return false, nil
	}
	if ok {
		return true, json.Unmarshal(raw, out)
	}
	return s.host.StorageGet(ctx, key, out)
}

func (s *Store) Flush(ctx context.Context) error {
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

func (s *Store) drain() {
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
		ctx, cancel := context.WithTimeout(pluginsdk.Own("save the ui state"), storeTimeout)
		err := s.write(ctx, key, raw)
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

func (s *Store) write(ctx context.Context, key string, raw json.RawMessage) error {
	if raw == nil {
		return s.host.StorageDelete(ctx, key)
	}
	return s.host.StorageSet(ctx, key, raw)
}
