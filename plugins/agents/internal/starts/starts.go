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
	active map[string]chan struct{}
	mu     sync.Mutex
	coming map[string]int
	closed map[string]time.Time
}

func (b *Book) Load(ctx context.Context, store Store, now time.Time) error {
	ids, err := store.StorageList(ctx, clientKey)
	if err != nil {
		return err
	}
	for _, key := range ids {
		r, ok, err := Find(ctx, store, strings.TrimPrefix(key, clientKey))
		if err != nil {
			return err
		}
		if ok && now.Sub(r.At) > pluginsdk.AppliedLife {
			if err := store.StorageDelete(ctx, key); err != nil {
				return err
			}
		}
	}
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

// Reserve serializes attempts for the same client id or report. No lock is
// held while waiting for the first caller to save the session.
func (b *Book) Reserve(ctx context.Context, id, from string) (func(), error) {
	for {
		b.mu.Lock()
		if b.active == nil {
			b.active = map[string]chan struct{}{}
		}
		wait := b.active[id]
		if wait == nil && from != "" {
			wait = b.active[from]
		}
		if wait == nil {
			done := make(chan struct{})
			b.active[id] = done
			if from != "" {
				b.active[from] = done
			}
			b.mu.Unlock()
			return func() {
				b.mu.Lock()
				delete(b.active, id)
				if from != "" {
					delete(b.active, from)
				}
				close(done)
				b.mu.Unlock()
			}, nil
		}
		b.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-wait:
		}
	}
}

// Receipt survives removal of the session. A pending attempt is also in the
// session record, in the same write as its first queued prompt.
type Receipt struct {
	Workspace string    `json:"workspace"`
	Seen      string    `json:"seen"`
	Session   string    `json:"session"`
	Existing  bool      `json:"existing,omitempty"`
	At        time.Time `json:"at"`
}

const clientKey = "starts/client/"

func Find(ctx context.Context, store Store, id string) (Receipt, bool, error) {
	var r Receipt
	ok, err := store.StorageGet(ctx, clientKey+id, &r)
	return r, ok, err
}

func Remember(ctx context.Context, store Store, id string, r Receipt) error {
	r.At = time.Now().UTC()
	return store.StorageSet(ctx, clientKey+id, r)
}
