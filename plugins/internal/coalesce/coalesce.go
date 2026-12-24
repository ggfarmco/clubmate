package coalesce

import "sync"

type Keyed struct {
	mu   sync.Mutex
	keys map[string]*queued
	wg   sync.WaitGroup
}

type queued struct {
	work func()
	done chan struct{}
}

func (k *Keyed) Go(key string, work func()) <-chan struct{} {
	k.mu.Lock()
	defer k.mu.Unlock()
	next, running := k.keys[key]
	if next != nil {
		return next.done
	}
	q := &queued{work: work, done: make(chan struct{})}
	if running {
		k.keys[key] = q
		return q.done
	}
	if k.keys == nil {
		k.keys = map[string]*queued{}
	}
	k.keys[key] = nil
	k.wg.Go(func() { k.run(key, q) })
	return q.done
}

func (k *Keyed) Alone(key string, work func() error) error {
	var err error
	for ran := false; !ran; {
		<-k.Go(key, func() { ran, err = true, work() })
	}
	return err
}

func (k *Keyed) Wait() {
	k.wg.Wait()
}

func (k *Keyed) run(key string, q *queued) {
	for q != nil {
		q.work()
		done := q.done
		q = k.take(key)
		close(done)
	}
}

func (k *Keyed) take(key string) *queued {
	k.mu.Lock()
	defer k.mu.Unlock()
	q := k.keys[key]
	if q == nil {
		delete(k.keys, key)
		return nil
	}
	k.keys[key] = nil
	return q
}
