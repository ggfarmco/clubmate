package coalesce

import (
	"context"
	"slices"
	"sync"
	"time"
)

const readTimeout = 5 * time.Second

type Lists[K, T comparable] struct {
	Limit int

	mu   sync.Mutex
	kept map[K]*list[T]
}

type list[T comparable] struct {
	items   []T
	fresh   bool
	reading bool
}

func (l *Lists[K, T]) Get(ctx context.Context, key K, read func(context.Context) ([]T, error), changed func(context.Context)) []T {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.kept[key]
	if e == nil {
		if l.kept == nil || l.Limit > 0 && len(l.kept) >= l.Limit {
			l.kept = map[K]*list[T]{}
		}
		e = &list[T]{}
		l.kept[key] = e
	}
	if !e.fresh && !e.reading {
		e.fresh, e.reading = true, true
		go l.read(context.WithoutCancel(ctx), key, e, read, changed)
	}
	return e.items
}

func (l *Lists[K, T]) Stale(match func(K) bool) []K {
	l.mu.Lock()
	defer l.mu.Unlock()
	var keys []K
	for key, e := range l.kept {
		if match(key) {
			e.fresh = false
			keys = append(keys, key)
		}
	}
	return keys
}

func (l *Lists[K, T]) Forget(match func(K) bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for key := range l.kept {
		if match(key) {
			delete(l.kept, key)
		}
	}
}

func (l *Lists[K, T]) read(ctx context.Context, key K, e *list[T], read func(context.Context) ([]T, error), changed func(context.Context)) {
	for {
		timed, cancel := context.WithTimeout(ctx, readTimeout)
		items, err := read(timed)
		cancel()
		again, differs := l.keep(key, e, items, err)
		if differs {
			changed(ctx)
		}
		if !again {
			return
		}
	}
}

func (l *Lists[K, T]) keep(key K, e *list[T], items []T, err error) (again, differs bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.kept[key] != e {
		return false, false
	}
	if !e.fresh {
		e.fresh = true
		return true, false
	}
	e.reading, e.fresh = false, err == nil
	if err != nil {
		return false, false
	}
	differs = !slices.Equal(e.items, items)
	e.items = items
	return false, differs
}
