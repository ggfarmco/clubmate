package main

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/plugins/internal/factoryapi"
)

const boardsWait = 200 * time.Millisecond

type boardCounts struct {
	mu   sync.Mutex
	last map[string]factoryapi.Presence
}

func (c *boardCounts) read(ctx context.Context, b backend) map[string]factoryapi.Presence {
	ctx, cancel := context.WithTimeout(ctx, boardsWait)
	defer cancel()
	var got map[string]factoryapi.Presence
	raw, err := b.Run(ctx, cmdid.FactoryPresence, "", nil)
	good := err == nil && json.Unmarshal(raw, &got) == nil && got != nil
	c.mu.Lock()
	defer c.mu.Unlock()
	if good {
		c.last = got
	}
	return c.last
}
