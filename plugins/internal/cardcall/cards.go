package cardcall

import (
	"context"
	"fmt"
	"maps"
	"os"
	"slices"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/coalesce"
	"clubmate/plugins/internal/factoryapi"
)

const (
	firstRead   = 2 * time.Second
	readTimeout = 10 * time.Second
)

type Host interface {
	RunCommand(ctx context.Context, id, workspaceID string, args, out any) error
}

type Cards struct {
	Host Host

	mu     sync.Mutex
	kept   map[string]*factoryapi.Refs
	errs   map[string]error
	asked  map[string]bool
	seen   map[string]bool
	reads  coalesce.Keyed
	events sync.Mutex
}

func (c *Cards) Draw(workspaceID string, again func()) *factoryapi.Refs {
	c.mu.Lock()
	defer c.mu.Unlock()
	kept := c.kept[workspaceID]
	if kept != nil || c.asked[workspaceID] || factoryapi.Off(c.errs[workspaceID]) {
		return kept
	}
	if c.asked == nil {
		c.asked = map[string]bool{}
	}
	c.asked[workspaceID] = true
	go func() {
		_, err := c.Refresh(context.Background(), workspaceID)
		c.mu.Lock()
		delete(c.asked, workspaceID)
		c.mu.Unlock()
		if err == nil {
			again()
		}
	}()
	return nil
}

func (c *Cards) Read(ctx context.Context, workspaceID string) *factoryapi.Refs {
	if kept := c.get(workspaceID); kept != nil {
		return kept
	}
	ctx, cancel := context.WithTimeout(ctx, firstRead)
	defer cancel()
	kept, _ := c.Refresh(ctx, workspaceID)
	return kept
}

func (c *Cards) Refresh(ctx context.Context, workspaceID string) (*factoryapi.Refs, error) {
	c.mu.Lock()
	if c.seen == nil {
		c.seen = map[string]bool{}
	}
	c.seen[workspaceID] = true
	c.mu.Unlock()
	done := c.reads.Go(workspaceID, func() { c.read(workspaceID) })
	select {
	case <-ctx.Done():
		return c.get(workspaceID), ctx.Err()
	case <-done:
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.kept[workspaceID], c.errs[workspaceID]
}

func (c *Cards) Event(ctx context.Context, ev pluginsdk.Event, draw func(workspaceID string, before, after *factoryapi.Refs)) {
	if _, ok := factoryapi.RefsEvent(ev); !ok {
		return
	}
	c.mu.Lock()
	workspaces := slices.Sorted(maps.Keys(c.seen))
	c.mu.Unlock()
	for _, ws := range workspaces {
		before, after := c.again(ctx, ws)
		draw(ws, before, after)
	}
}

func (c *Cards) Forget(workspaceID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.seen, workspaceID)
	delete(c.kept, workspaceID)
	delete(c.errs, workspaceID)
}

func (c *Cards) get(workspaceID string) *factoryapi.Refs {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.kept[workspaceID]
}

func (c *Cards) again(ctx context.Context, workspaceID string) (before, after *factoryapi.Refs) {
	c.events.Lock()
	defer c.events.Unlock()
	before = c.get(workspaceID)
	after, err := c.Refresh(ctx, workspaceID)
	if err != nil && !factoryapi.Off(err) {
		fmt.Fprintf(os.Stderr, "read the cards: %v\n", err)
	}
	return before, after
}

func (c *Cards) read(workspaceID string) {
	fresh, err := readRefs(c.Host, workspaceID)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.kept == nil {
		c.kept, c.errs = map[string]*factoryapi.Refs{}, map[string]error{}
	}
	if err == nil {
		c.kept[workspaceID] = fresh
		delete(c.errs, workspaceID)
		return
	}
	if factoryapi.Off(err) {
		delete(c.kept, workspaceID)
	}
	c.errs[workspaceID] = err
}

func readRefs(h Host, workspaceID string) (*factoryapi.Refs, error) {
	ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
	defer cancel()
	var refs factoryapi.Refs
	if err := h.RunCommand(ctx, cmdid.FactoryRefs, workspaceID, struct{}{}, &refs); err != nil {
		return nil, fmt.Errorf("cards of %s: %w", workspaceID, err)
	}
	return refs.Index(), nil
}
