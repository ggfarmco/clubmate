// Package copyspend keeps what the copies of a session spent. A copy answers questions about a document and has no record of its own, so its
// spend belongs to the author it was made from.
package copyspend

import (
	"context"
	"maps"
	"strings"
	"sync"
	"time"
)

const (
	prefix     = "docthreads-spend/"
	storeLimit = 5 * time.Second
)

type KV interface {
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageList(ctx context.Context, prefix string) ([]string, error)
	StorageDeletePrefix(ctx context.Context, prefix string) error
}

// Book writes one record for each author. Nothing that draws a screen waits for its lock.
type Book struct {
	store KV
	mu    sync.Mutex
	// spaces has the records of each workspace that somebody read, by author.
	spaces map[string]map[string]Record
}

func New(store KV) *Book { return &Book{store: store, spaces: map[string]map[string]Record{}} }

// Of gives the spend of the copies in a workspace, by author. The pieces are not for a change.
func (b *Book) Of(ctx context.Context, workspace string) (map[string]Record, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	records, err := b.readLocked(ctx, workspace)
	return maps.Clone(records), err
}

// readLocked does not keep a read that failed.
func (b *Book) readLocked(ctx context.Context, workspace string) (map[string]Record, error) {
	if records := b.spaces[workspace]; records != nil {
		return records, nil
	}
	ctx, cancel := context.WithTimeout(ctx, storeLimit)
	defer cancel()
	start := prefix + workspace + "/"
	keys, err := b.store.StorageList(ctx, start)
	if err != nil {
		return nil, err
	}
	records := make(map[string]Record, len(keys))
	for _, key := range keys {
		var r Record
		if _, err := b.store.StorageGet(ctx, key, &r); err != nil {
			return nil, err
		}
		records[strings.TrimPrefix(key, start)] = r
	}
	b.spaces[workspace] = records
	return records, nil
}

// Report returns what the author spent since the last report of this copy.
func (b *Book) Report(ctx context.Context, workspace, author string, rep Report) (float64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	records, err := b.readLocked(ctx, workspace)
	if err != nil {
		return 0, err
	}
	next, usd := charge(records[author], rep)
	if next.Writes == records[author].Writes {
		return 0, nil
	}
	ctx, cancel := context.WithTimeout(ctx, storeLimit)
	defer cancel()
	if err := b.store.StorageSet(ctx, prefix+workspace+"/"+author, next); err != nil {
		return 0, err
	}
	records[author] = next
	return usd, nil
}

// Workspaces are those with a record.
func (b *Book) Workspaces(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, storeLimit)
	defer cancel()
	keys, err := b.store.StorageList(ctx, prefix)
	var out []string
	for _, key := range keys {
		workspace, _, _ := strings.Cut(strings.TrimPrefix(key, prefix), "/")
		out = append(out, workspace)
	}
	return out, err
}

// Forget drops the spend of a deleted workspace.
func (b *Book) Forget(ctx context.Context, workspace string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, storeLimit)
	defer cancel()
	delete(b.spaces, workspace)
	return b.store.StorageDeletePrefix(ctx, prefix+workspace+"/")
}
