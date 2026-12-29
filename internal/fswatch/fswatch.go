//go:build darwin

package fswatch

import (
	"sync"
	"time"

	"github.com/fsnotify/fsevents"
)

const (
	latency = 200 * time.Millisecond

	lossy = fsevents.MustScanSubDirs | fsevents.KernelDropped | fsevents.UserDropped
)

func Watch(roots, gitRoots []string, overflowOver int, fn func(paths []string, overflow bool)) (func(), error) {
	es := &fsevents.EventStream{
		Paths:   roots,
		Latency: latency,
		Flags:   fsevents.FileEvents,
		Events:  make(chan []fsevents.Event),
	}
	if err := es.Start(); err != nil {
		return nil, err
	}
	quit := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		keep := keeper(gitRoots)
		pending := newPending(keep, overflowOver)
		var flush <-chan time.Time
		for {
			select {
			case batch := <-es.Events:
				pending.add(batch)
				if flush == nil && !pending.empty() {
					flush = time.After(latency)
				}
			case <-flush:
				flush = nil
				pending.emit(fn)
			case <-quit:
				stopped := make(chan struct{})
				go func() {
					defer close(stopped)
					es.Stop()
				}()
				for {
					select {
					case <-es.Events:
					case <-stopped:
						return
					}
				}
			}
		}
	}()
	return sync.OnceFunc(func() {
		close(quit)
		<-finished
	}), nil
}

func (p *pending) add(batch []fsevents.Event) {
	for _, ev := range batch {
		if p.overflow {
			return
		}
		if ev.Flags&lossy != 0 {
			p.setOverflow()
			return
		}
		p.record(ev.Path)
	}
}
