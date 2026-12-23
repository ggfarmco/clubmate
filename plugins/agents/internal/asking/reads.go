package asking

import (
	"context"
	"slices"
	"sync"
	"time"
)

const (
	readLimit = 3 * time.Second
	readAgain = time.Second
	readTries = 15
)

type ReadKey struct {
	Workspace string
	Step      string
	Part      string
}

type Load func(ctx context.Context) (value any, again bool, err error)

type reads struct {
	mu    sync.Mutex
	byKey map[ReadKey]*read
}

type read struct {
	value any
	err   error
	busy  bool
	stale bool
	tries int
}

func (f *Flows) Read(key ReadKey, load Load, changed func()) (any, error) {
	r := &f.reads
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byKey == nil {
		r.byKey = map[ReadKey]*read{}
	}
	e := r.byKey[key]
	if e == nil {
		e = &read{stale: true}
		r.byKey[key] = e
	}
	if e.stale && !e.busy {
		e.stale, e.busy = false, true
		go r.load(key, e, load, changed)
	}
	return e.value, e.err
}

func (r *reads) load(key ReadKey, e *read, load Load, changed func()) {
	ctx, cancel := context.WithTimeout(context.Background(), readLimit)
	defer cancel()
	value, again, err := load(ctx)
	r.mu.Lock()
	e.busy, e.err = false, err
	if err == nil {
		e.value = value
	}
	e.tries++
	again = again && err == nil && e.tries < readTries
	r.mu.Unlock()
	changed()
	if again {
		time.AfterFunc(readAgain, func() {
			if r.stale(key) {
				changed()
			}
		})
	}
}

func (r *reads) stale(key ReadKey) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	e := r.byKey[key]
	if e == nil {
		return false
	}
	e.stale, e.err = true, nil
	return true
}

func (f *Flows) StaleRead(key ReadKey) bool {
	return f.reads.stale(key)
}

func (f *Flows) StaleReads(workspace string) {
	r := &f.reads
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, e := range r.byKey {
		if key.Workspace == workspace {
			e.stale, e.tries = true, 0
		}
	}
}

func (f *Flows) KeepReads(workspace string) {
	var keep []string
	f.mu.Lock()
	for id, p := range f.passes {
		if id.Workspace == workspace && p.Open {
			keep = append(keep, p.Current)
		}
	}
	f.mu.Unlock()
	r := &f.reads
	r.mu.Lock()
	defer r.mu.Unlock()
	for key := range r.byKey {
		shared := key.Step == "" && len(keep) > 0
		if key.Workspace == workspace && !shared && !slices.Contains(keep, key.Step) {
			delete(r.byKey, key)
		}
	}
}

func (f *Flows) GaveUp(key ReadKey) bool {
	r := &f.reads
	r.mu.Lock()
	defer r.mu.Unlock()
	e := r.byKey[key]
	return e != nil && e.tries >= readTries
}
