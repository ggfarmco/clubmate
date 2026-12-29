package hub

import (
	"context"
	"fmt"
	"sync"
	"time"
)

const logKey = "hub."

type Log struct {
	host Host
	mu   sync.Mutex
}

func NewLog(host Host) *Log {
	return &Log{host: host}
}

func (l *Log) Post(ctx context.Context, workspaceID string, d Draft, open func() []Member) (Entry, []string, error) {
	var e Entry
	var deferred []string
	err := l.change(ctx, workspaceID, open, func(h history) history {
		h, e, deferred = add(h, d, time.Now().UTC())
		return h
	})
	return e, deferred, err
}

func (l *Log) DropWakes(ctx context.Context, workspaceID string, id int64, failed []string, open func() []Member) error {
	return l.change(ctx, workspaceID, open, func(h history) history { return dropWakes(h, id, failed) })
}

func (l *Log) Read(ctx context.Context, workspaceID, channel string, since *int64, limit int) ([]Entry, error) {
	h, err := l.load(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	return page(h.Messages, channel, since, limit), nil
}

func (l *Log) Block(ctx context.Context, workspaceID string, r Reader) (string, Told, error) {
	h, err := l.load(ctx, workspaceID)
	if err != nil {
		return "", Told{}, err
	}
	text, told := block(h.Messages, r)
	return text, told, nil
}

func (l *Log) load(ctx context.Context, workspaceID string) (history, error) {
	var h history
	_, err := l.host.StorageGet(ctx, logKey+workspaceID, &h)
	return h, err
}

func (l *Log) change(ctx context.Context, workspaceID string, open func() []Member, edit func(history) history) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	h, err := l.load(ctx, workspaceID)
	if err != nil {
		return fmt.Errorf("hub: read: %w", err)
	}
	h = prune(edit(h), time.Now(), open())
	if err := l.host.StorageSet(ctx, logKey+workspaceID, h); err != nil {
		return fmt.Errorf("hub: store: %w", err)
	}
	return nil
}
