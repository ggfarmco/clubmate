package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
)

const (
	testSlotKind     = "tl"
	testSlotPauseMax = 8 * time.Minute
)

var errTestSlotUnknown = errors.New("no such test slot request")

type testSlotArgs struct {
	Request string `json:"request"`
	Label   string `json:"label"`
	PID     int    `json:"pid"`
	Release bool   `json:"release"`
}

type testSlotReply struct {
	Request string `json:"request"`
	Paused  string `json:"paused,omitempty"`
}

type testSlotPaused struct{ by string }

func (e testSlotPaused) Error() string { return fmt.Sprintf(slotWhyPause, e.by) }

type testSlotHold struct {
	started func(int)
	release func()
}

type testSlots struct {
	mu   sync.Mutex
	held map[string]testSlotHold
}

func (a *app) testSlotCommand(ctx context.Context, cmd pluginsdk.CommandRun, args testSlotArgs) (any, error) {
	if cmd.Via != gitPlugin {
		return nil, errGitOnly
	}
	t := &a.testSlots
	switch {
	case args.Request == "":
		started, release, err := a.acquireStepSlotUnless(ctx, kindTest, args.Label, func(string) {}, a.testSlotPause)
		if paused, ok := errors.AsType[testSlotPaused](err); ok {
			return testSlotReply{Paused: paused.by}, nil
		}
		if err != nil {
			return nil, err
		}
		request := id.New(testSlotKind)
		t.mu.Lock()
		if t.held == nil {
			t.held = map[string]testSlotHold{}
		}
		t.held[request] = testSlotHold{started: started, release: release}
		t.mu.Unlock()
		return testSlotReply{Request: request}, nil
	case args.Release:
		t.mu.Lock()
		hold, ok := t.held[args.Request]
		delete(t.held, args.Request)
		t.mu.Unlock()
		if ok {
			hold.release()
		}
		return nil, nil
	default:
		t.mu.Lock()
		hold, ok := t.held[args.Request]
		t.mu.Unlock()
		if !ok {
			return nil, errTestSlotUnknown
		}
		hold.started(args.PID)
		return nil, nil
	}
}

func (a *app) testSlotPause(waited time.Duration) error {
	b := &a.resources
	b.mu.Lock()
	defer b.mu.Unlock()
	if p := b.pausedLocked(); p != nil && waited >= min(b.maxWaitLocked(), testSlotPauseMax) {
		return testSlotPaused{by: p.Label}
	}
	return nil
}
