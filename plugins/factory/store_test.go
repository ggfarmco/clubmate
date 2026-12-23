package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"

	"clubmate/pkg/pluginsdk"
)

type memKV struct {
	mu         sync.Mutex
	data       map[string][]byte
	failPrefix string
	hang       bool
}

func newMemKV() *memKV {
	return &memKV{data: map[string][]byte{}}
}

func (k *memKV) StorageList(ctx context.Context, prefix string) ([]string, error) {
	k.mu.Lock()
	if k.hang {
		k.mu.Unlock()
		<-ctx.Done()
		return nil, ctx.Err()
	}
	defer k.mu.Unlock()
	var keys []string
	for key := range k.data {
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys, nil
}

func (k *memKV) StorageGet(_ context.Context, key string, out any) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	raw, ok := k.data[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(raw, out)
}

func (k *memKV) StorageSet(_ context.Context, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.failPrefix != "" && strings.HasPrefix(key, k.failPrefix) {
		return errors.New("storage is down")
	}
	k.data[key] = raw
	return nil
}

func (k *memKV) StorageDelete(_ context.Context, key string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.data, key)
	return nil
}

func (k *memKV) StorageDeletePrefix(_ context.Context, prefix string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	for key := range k.data {
		if strings.HasPrefix(key, prefix) {
			delete(k.data, key)
		}
	}
	return nil
}

type fakePublisher struct {
	mu     sync.Mutex
	topics []string
	body   []json.RawMessage
	err    error
}

func (p *fakePublisher) Publish(_ context.Context, topic string, payload any) (pluginsdk.Event, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return pluginsdk.Event{}, p.err
	}
	raw, err := json.Marshal(payload)
	p.topics = append(p.topics, topic)
	p.body = append(p.body, raw)
	return pluginsdk.Event{}, err
}
