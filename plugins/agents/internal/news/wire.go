package news

import (
	"maps"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
)

const (
	retryAfter = 5 * time.Second
	tellAgain  = "again"
)

type Batch[R any] struct {
	Sessions map[string]R
	Runs     map[string]bool
	Events   []pluginsdk.Event
	Pass     bool
	Spaces   bool
}

func NewBatch[R any]() Batch[R] {
	return Batch[R]{Sessions: map[string]R{}, Runs: map[string]bool{}}
}

type Wire[R any] struct {
	Store *Store
	wake  chan struct{}

	mu    sync.Mutex
	next  Batch[R]
	retry *time.Timer
	told  map[string]string
	names map[string]string
	home  string
}

func NewWire[R any](store *Store) *Wire[R] {
	return &Wire[R]{Store: store, wake: make(chan struct{}, 1), next: NewBatch[R](), told: map[string]string{}}
}

func (w *Wire[R]) Run(quit <-chan struct{}, every time.Duration, batch func()) {
	again := time.NewTicker(every)
	defer again.Stop()
	for {
		select {
		case <-quit:
			return
		case <-again.C:
			w.Again()
		case <-w.wake:
			batch()
		}
	}
}

func (w *Wire[R]) View(workspace string) *View {
	if w == nil {
		return &View{}
	}
	return w.Store.View(workspace)
}

func (w *Wire[R]) poke() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *Wire[R]) add(change func(*Batch[R])) {
	if w == nil {
		return
	}
	w.mu.Lock()
	change(&w.next)
	w.mu.Unlock()
	w.poke()
}

func (w *Wire[R]) Stored(id string, rec R) {
	w.add(func(b *Batch[R]) { b.Sessions[id] = rec })
}

func (w *Wire[R]) RunsChanged(workspace string) {
	w.add(func(b *Batch[R]) { b.Runs[workspace] = true })
}

func (w *Wire[R]) Event(ev pluginsdk.Event) {
	w.add(func(b *Batch[R]) { b.Events = append(b.Events, ev) })
}

func (w *Wire[R]) Again() {
	w.add(func(b *Batch[R]) { b.Pass = true })
}

func (w *Wire[R]) SpacesChanged() {
	w.add(func(b *Batch[R]) { b.Spaces = true })
}

func (w *Wire[R]) Take() Batch[R] {
	w.mu.Lock()
	defer w.mu.Unlock()
	taken := w.next
	w.next = NewBatch[R]()
	return taken
}

func (w *Wire[R]) PutBack(left Batch[R]) {
	if len(left.Sessions)+len(left.Runs)+len(left.Events) == 0 && !left.Pass {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for id, rec := range left.Sessions {
		if _, newer := w.next.Sessions[id]; !newer {
			w.next.Sessions[id] = rec
		}
	}
	maps.Copy(w.next.Runs, left.Runs)
	w.next.Events, w.next.Pass = append(left.Events, w.next.Events...), w.next.Pass || left.Pass
	if w.retry != nil {
		w.retry.Stop()
	}
	w.retry = time.AfterFunc(retryAfter, w.poke)
}

func (w *Wire[R]) Untold(workspace string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.told[workspace] = tellAgain
}

func (w *Wire[R]) Tell(workspace string) bool {
	words := w.Store.View(workspace).Away.Words()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.told[workspace] == words {
		return false
	}
	w.told[workspace] = words
	return true
}

func (w *Wire[R]) Spaces() (map[string]string, string) {
	if w == nil {
		return nil, ""
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return maps.Clone(w.names), w.home
}

func (w *Wire[R]) SetSpaces(names map[string]string, home string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.names, w.home = names, home
}
