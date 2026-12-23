package main

import (
	"context"
	"time"
)

const (
	returnedTopic   = "remote.returned"
	lastHereKey     = "last-here"
	returnedFrom    = 5 * time.Minute
	lastHereEvery   = time.Minute
	returnedTimeout = 5 * time.Second
)

type returnedEvent struct {
	Since time.Time `json:"since"`
	Until time.Time `json:"until"`
}

type lastHere struct {
	At time.Time `json:"at"`
}

type returnTracker struct {
	kv      kvStore
	publish func(ctx context.Context, ev returnedEvent) error

	loaded bool
	here   time.Time
	saved  time.Time
}

func (s *server) trackReturn(ctx context.Context) {
	now := s.now()
	seen := s.hub.lastUse(now)
	if at, ok := s.presence.lastInput(); ok && at.After(seen) {
		seen = at
	}
	s.returns.tick(ctx, now, seen)
}

func (t *returnTracker) tick(ctx context.Context, now, seen time.Time) {
	ctx, cancel := context.WithTimeout(ctx, returnedTimeout)
	defer cancel()
	now, seen = now.Round(0), seen.Round(0)
	if !t.loaded {
		var stored lastHere
		if _, err := t.kv.StorageGet(ctx, lastHereKey, &stored); err != nil {
			logf("load the last presence: %v", err)
			return
		}
		t.here, t.saved, t.loaded = stored.At, stored.At, true
	}
	if t.here.After(now) {
		t.here = now
	}
	if !seen.After(t.here) {
		return
	}
	returned := !t.here.IsZero() && seen.Sub(t.here) >= returnedFrom
	if returned {
		if err := t.publish(ctx, returnedEvent{Since: t.here, Until: seen}); err != nil {
			logf("publish %s: %v", returnedTopic, err)
			return
		}
	}
	t.here = seen
	if !returned && seen.Sub(t.saved) < lastHereEvery && seen.After(t.saved) {
		return
	}
	if err := t.kv.StorageSet(ctx, lastHereKey, lastHere{At: seen}); err != nil {
		logf("save the last presence: %v", err)
		return
	}
	t.saved = seen
}

func (a *app) publishReturn(ctx context.Context, ev returnedEvent) error {
	_, err := a.host.Publish(ctx, returnedTopic, ev)
	return err
}
