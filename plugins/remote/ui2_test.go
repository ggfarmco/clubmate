package main

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"

	"clubmate/pkg/pluginsdk"
)

type fakeUI2 struct {
	mu      sync.Mutex
	opens   []pluginsdk.UIOpen
	closes  []string
	acks    []frameAck
	acts    []uiActCall
	windows []uiWindowCall
	onOpen  func(sub string)
}

type frameAck struct {
	sub string
	rev int64
}

func (b *fakeBackend) UIScreens(context.Context) ([]json.RawMessage, error) {
	return []json.RawMessage{json.RawMessage(`{"id":"cron.jobs","plugin":"cron","scope":"workspace"}`), json.RawMessage(`{"id":"settings.general","plugin":"settings","scope":"app"}`)}, nil
}

func (b *fakeBackend) UIOpen(_ context.Context, p pluginsdk.UIOpen) (string, error) {
	b.ui2.mu.Lock()
	b.ui2.opens = append(b.ui2.opens, p)
	sub, hook := "scr_"+strconv.Itoa(len(b.ui2.opens)), b.ui2.onOpen
	b.ui2.mu.Unlock()
	if hook != nil {
		hook(sub)
	}
	return sub, nil
}

func (b *fakeBackend) UIClose(_ context.Context, sub string) error {
	b.ui2.mu.Lock()
	defer b.ui2.mu.Unlock()
	b.ui2.closes = append(b.ui2.closes, sub)
	return nil
}

func (b *fakeBackend) UIFrameAck(_ context.Context, sub string, rev int64) error {
	b.ui2.mu.Lock()
	defer b.ui2.mu.Unlock()
	b.ui2.acks = append(b.ui2.acks, frameAck{sub: sub, rev: rev})
	return nil
}

func (b *fakeBackend) UIAct(_ context.Context, p uiActCall) (json.RawMessage, error) {
	b.ui2.mu.Lock()
	defer b.ui2.mu.Unlock()
	b.ui2.acts = append(b.ui2.acts, p)
	return json.RawMessage(`{"result":"ok"}`), nil
}

func (b *fakeBackend) UIWindow(_ context.Context, p uiWindowCall) (json.RawMessage, error) {
	b.ui2.mu.Lock()
	defer b.ui2.mu.Unlock()
	b.ui2.windows = append(b.ui2.windows, p)
	return json.RawMessage(`{"more":true}`), nil
}
