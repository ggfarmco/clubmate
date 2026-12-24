package main

import (
	"context"
	"slices"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
)

type dueWorkspaces struct {
	settle time.Duration
	wake   chan struct{}
	mu     sync.Mutex
	all    bool
	due    map[string]bool
}

func newDueWorkspaces(settle time.Duration) *dueWorkspaces {
	return &dueWorkspaces{settle: settle, wake: make(chan struct{}, 1), due: map[string]bool{}}
}

func (d *dueWorkspaces) ask(workspaces ...string) {
	d.mu.Lock()
	for _, ws := range workspaces {
		if ws == "" {
			d.all = true
		} else {
			d.due[ws] = true
		}
	}
	d.mu.Unlock()
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

func (d *dueWorkspaces) take() (due []string, all bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for ws := range d.due {
		due = append(due, ws)
	}
	all = d.all
	clear(d.due)
	d.all = false
	slices.Sort(due)
	return due, all
}

func (d *dueWorkspaces) run(ctx context.Context, read func(due []string, all bool)) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-d.wake:
		}
		if !pluginsdk.Sleep(ctx, d.settle) {
			return
		}
		read(d.take())
	}
}
