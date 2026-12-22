package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"time"

	"clubmate/internal/buildinfo"
	"clubmate/pkg/metrics"
)

const (
	consentKey = "consent." + metrics.KindSpeed
	sentKey    = "sent." + metrics.KindSpeed
	lastKey    = "lastSent." + metrics.KindSpeed
	rejectKey  = "reject." + metrics.KindSpeed
	idBytes    = 16
)

var (
	errNotRelease = errors.New("only release builds can send speed data")
	errNotSaved   = errors.New("could not save the choice")
)

type consentArgs struct {
	Kind string `json:"kind"`
	On   bool   `json:"on"`
}

type consent struct {
	ID       string `json:"id"`
	SinceDay string `json:"sinceDay"`
}

type lastSent struct {
	Day         string    `json:"day,omitempty"`
	At          time.Time `json:"at,omitzero"`
	Upto        string    `json:"upto,omitempty"`
	FailedSince time.Time `json:"failedSince,omitzero"`
	Answered    bool      `json:"answered,omitempty"`
}

type sharing struct {
	consent *consent
	ctx     context.Context
	cancel  context.CancelFunc
	paused  bool
	failed  bool
	sent    map[string]string
	reject  map[string]string
	last    lastSent
	waiting int
	next    time.Time
}

func (a *app) loadSharing(ctx context.Context) error {
	var s sharing
	var c consent
	found, err := a.h.StorageGet(ctx, consentKey, &c)
	if err != nil {
		return fmt.Errorf("load the consent: %w", err)
	}
	for key, out := range map[string]any{sentKey: &s.sent, lastKey: &s.last, rejectKey: &s.reject} {
		if _, err := a.h.StorageGet(ctx, key, out); err != nil {
			return fmt.Errorf("load %s: %w", key, err)
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.share = s
	if found {
		a.share.allow(a.bg, &c)
	}
	return nil
}

func (s *sharing) allow(ctx context.Context, c *consent) {
	s.consent, s.paused, s.failed = c, false, false
	s.ctx, s.cancel = context.WithCancel(ctx)
}

func (s *sharing) pause() {
	s.paused = true
	if s.cancel != nil {
		s.cancel()
	}
}

func (s *sharing) stop() {
	s.pause()
	s.consent, s.paused, s.failed, s.waiting = nil, false, false, 0
}

func (a *app) sharing() sharing {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.share
	s.sent, s.reject = maps.Clone(s.sent), maps.Clone(s.reject)
	return s
}

func (a *app) setConsent(ctx context.Context, args consentArgs) error {
	if args.Kind != metrics.KindSpeed {
		return metrics.ErrUnknownKind
	}
	defer a.changed()
	defer a.refreshPreview()
	if args.On {
		return a.consentOn(ctx)
	}
	return a.consentOff(ctx)
}

func (a *app) consentOn(ctx context.Context) error {
	if !a.sends() {
		return errNotRelease
	}
	a.consentMu.Lock()
	defer a.consentMu.Unlock()
	if a.sharing().consent != nil {
		return nil
	}
	id := make([]byte, idBytes)
	if _, err := rand.Read(id); err != nil {
		return err
	}
	c := &consent{ID: hex.EncodeToString(id), SinceDay: a.now().UTC().AddDate(0, 0, 1).Format(metrics.DayFormat)}
	last := a.sharing().last
	last.FailedSince, last.Answered = time.Time{}, false
	if err := errors.Join(a.set(ctx, lastKey, last), a.set(ctx, consentKey, c)); err != nil {
		logError("forget the consent that was not saved", a.drop(ctx, consentKey))
		a.mu.Lock()
		defer a.mu.Unlock()
		a.share.failed = true
		return fmt.Errorf("%w: %w", errNotSaved, err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.share.last = last
	a.share.allow(a.bg, c)
	return nil
}

func (a *app) consentOff(ctx context.Context) error {
	a.consentMu.Lock()
	defer a.consentMu.Unlock()
	if !a.pauseSharing() {
		return nil
	}
	err := a.drop(ctx, consentKey)
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		a.share.failed = true
		return fmt.Errorf("%w: %w", errNotSaved, err)
	}
	a.share.stop()
	return nil
}

func (a *app) pauseSharing() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.share.consent == nil {
		a.share.failed = false
		return false
	}
	a.share.pause()
	return true
}

func (a *app) set(ctx context.Context, key string, v any) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return a.h.StorageSet(ctx, key, v)
}

func (a *app) drop(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return a.h.StorageDelete(ctx, key)
}

func (a *app) sends() bool {
	return a.build.flavor == "release" && metrics.ReleaseVersion(a.build.version)
}

type build struct {
	version string
	flavor  string
}

func thisBuild() build {
	return build{version: buildinfo.Version, flavor: buildinfo.Flavor}
}
