package starts

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
)

const closedKey = "starts/closed/"

type Store interface {
	StorageList(ctx context.Context, prefix string) ([]string, error)
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageDelete(ctx context.Context, key string) error
}

type Book struct {
	mu     sync.Mutex
	coming map[string]int
	closed map[string]time.Time
}

func (b *Book) Load(ctx context.Context, store Store, now time.Time) error {
	keys, err := store.StorageList(ctx, closedKey)
	if err != nil {
		return fmt.Errorf("read the closed starts: %w", err)
	}
	for _, key := range keys {
		var at time.Time
		if _, err := store.StorageGet(ctx, key, &at); err != nil {
			return fmt.Errorf("read a closed start: %w", err)
		}
		if now.Sub(at) >= pluginsdk.AppliedLife {
			if err := store.StorageDelete(ctx, key); err != nil {
				return fmt.Errorf("drop a closed start: %w", err)
			}
			continue
		}
		b.mark(strings.TrimPrefix(key, closedKey), at)
	}
	return nil
}

func (b *Book) Come(session string) (gone func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.coming == nil {
		b.coming = map[string]int{}
	}
	b.coming[session]++
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.coming[session]--; b.coming[session] <= 0 {
			delete(b.coming, session)
		}
	}
}

func (b *Book) Facts(session string) Facts {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, closed := b.closed[session]
	return Facts{Coming: b.coming[session] > 0, Closed: closed}
}

func (b *Book) Close(session string, now time.Time) {
	b.mark(session, now)
}

func (b *Book) Keep(ctx context.Context, store Store, session string, now time.Time) error {
	if err := store.StorageSet(ctx, closedKey+session, now); err != nil {
		b.mu.Lock()
		delete(b.closed, session)
		b.mu.Unlock()
		return fmt.Errorf("close the start: %w", err)
	}
	return nil
}

func (b *Book) mark(session string, at time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed == nil {
		b.closed = map[string]time.Time{}
	}
	b.closed[session] = at
}
