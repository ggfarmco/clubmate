package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/pkg/pluginsdk"
)

const (
	requestPrefix   = "req/"
	requestKeep     = 7 * 24 * time.Hour
	requestPruneGap = 6 * time.Hour
	maxRequestID    = 64
)

type requestRecord struct {
	At time.Time `json:"at"`
}

// requestLog removes the answers that builds of the old phone protocol kept.
type requestLog struct {
	kv  kvStore
	now func() time.Time
}

func newRequestLog(kv kvStore, now func() time.Time) *requestLog {
	return &requestLog{kv: kv, now: now}
}

func validRequestID(id string) bool {
	if id == "" || len(id) > maxRequestID {
		return false
	}
	return !strings.ContainsFunc(id, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_')
	})
}

func (l *requestLog) prune(ctx context.Context) error {
	keys, err := l.kv.StorageList(ctx, requestPrefix)
	if err != nil {
		return err
	}
	cutoff := l.now().Add(-requestKeep)
	for _, key := range keys {
		var rec requestRecord
		found, err := l.kv.StorageGet(ctx, key, &rec)
		if err != nil {
			return err
		}
		if found && rec.At.Before(cutoff) {
			if err := l.kv.StorageDelete(ctx, key); err != nil {
				return err
			}
		}
	}
	return nil
}

func (l *requestLog) pruneLoop(ctx context.Context) {
	ticker := time.NewTicker(requestPruneGap)
	defer ticker.Stop()
	for {
		if err := l.prune(ctx); err != nil {
			logf("prune requests: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func outcomeUnknown(err error) bool {
	if pe, ok := pluginsdk.PluginErrorOf(err); ok {
		return contextMessage(pe.Message)
	}
	if _, ok := errors.AsType[*jsonrpc2.Error](err); ok {
		return false
	}
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}

func pluginRefusal(err error) bool {
	pe, ok := pluginsdk.PluginErrorOf(err)
	return ok && !contextMessage(pe.Message)
}

func contextMessage(message string) bool {
	return strings.HasSuffix(message, context.DeadlineExceeded.Error()) || strings.HasSuffix(message, context.Canceled.Error())
}
