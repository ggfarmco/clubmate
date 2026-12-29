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
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/coalesce"
	"clubmate/plugins/internal/factoryapi"
)

const (
	firstRead   = 2 * time.Second
	readTimeout = 10 * time.Second
	readReason  = "read the cards for links"
)

type Host interface {
	RunCommand(ctx context.Context, id, workspaceID string, args, out any) error
}

// Reader is the plugin that keeps the cards. The kept list is one for all, so the plugin reads it as itself.
type Reader interface {
	Host
	Own(reason string) context.Context
}

// Cards keeps the cards of each workspace. Each reply holds only the cards of the boards that the asker of ctx may watch.
type Cards struct {
	Host Reader

	mu     sync.Mutex
	kept   map[string]*factoryapi.Refs
	errs   map[string]error
	asked  map[string]bool
	seen   map[string]bool
	reads  coalesce.Keyed
	events sync.Mutex
}

func (c *Cards) Draw(ctx context.Context, workspaceID string, again func(context.Context)) *factoryapi.Refs {
	c.mu.Lock()
	defer c.mu.Unlock()
	kept := c.kept[workspaceID]
	if kept != nil || c.asked[workspaceID] || factoryapi.Off(c.errs[workspaceID]) {
		return seenBy(ctx, kept)
	}
	if c.asked == nil {
		c.asked = map[string]bool{}
	}
	c.asked[workspaceID] = true
	go func() {
		own := c.Host.Own(readReason)
		_, err := c.Refresh(own, workspaceID)
		c.mu.Lock()
		delete(c.asked, workspaceID)
		c.mu.Unlock()
		if err == nil {
			again(own)
		}
	}()
	return nil
}

func (c *Cards) Read(ctx context.Context, workspaceID string) *factoryapi.Refs {
	if kept := c.get(workspaceID); kept != nil {
		return seenBy(ctx, kept)
	}
	return c.Fresh(ctx, workspaceID)
}

// Fresh reads the cards again, for a call that names a card: the event of a card made just now comes later. When the read fails or is slow, it gives the kept list.
func (c *Cards) Fresh(ctx context.Context, workspaceID string) *factoryapi.Refs {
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
		return seenBy(ctx, c.get(workspaceID)), ctx.Err()
	case <-done:
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return seenBy(ctx, c.kept[workspaceID]), c.errs[workspaceID]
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

func seenBy(ctx context.Context, refs *factoryapi.Refs) *factoryapi.Refs {
	by, asked := pluginsdk.SubjectFrom(ctx)
	if refs == nil || !asked || by.Person == contract.PersonOwner {
		return refs
	}
	return refs.Only(func(c factoryapi.CardRef) bool { return by.MayOn(c.Board, contract.RightBoardWatch) })
}

func readRefs(h Reader, workspaceID string) (*factoryapi.Refs, error) {
	ctx, cancel := context.WithTimeout(h.Own(readReason), readTimeout)
	defer cancel()
	var refs factoryapi.Refs
	if err := h.RunCommand(ctx, cmdid.FactoryRefs, workspaceID, struct{}{}, &refs); err != nil {
		return nil, fmt.Errorf("cards of %s: %w", workspaceID, err)
	}
	return refs.Index(), nil
}
