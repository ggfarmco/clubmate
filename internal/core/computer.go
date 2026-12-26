package core

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"

	"clubmate/internal/kv"
	"clubmate/pkg/contract"
)

const (
	computerNamespace = "core"
	computerOldHome   = "remote"
	computerKey       = "computer"
)

type Computer struct {
	store *kv.Store
	mu    sync.Mutex
	now   contract.Computer
}

func OpenComputer(ctx context.Context, store *kv.Store) (*Computer, error) {
	c := &Computer{store: store}
	for _, namespace := range []string{computerNamespace, computerOldHome} {
		raw, found, err := store.Get(ctx, namespace, computerKey)
		if err != nil {
			return nil, fmt.Errorf("read the computer id: %w", err)
		}
		if !found {
			continue
		}
		if err := json.Unmarshal(raw, &c.now); err != nil {
			return nil, fmt.Errorf("read the computer id: %w", err)
		}
		if c.now.ID == "" {
			continue
		}
		if namespace == computerNamespace {
			return c, nil
		}
		return c, c.save(ctx, c.now)
	}
	name, _ := os.Hostname()
	return c, c.save(ctx, contract.Computer{ID: rand.Text(), Name: strings.TrimSuffix(name, ".local")})
}

func (c *Computer) Get() contract.Computer {
	if c == nil {
		return contract.Computer{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *Computer) Rename(ctx context.Context, name string) (contract.Computer, error) {
	next := c.Get()
	if name == "" || name == next.Name {
		return next, nil
	}
	next.Name = name
	return next, c.save(ctx, next)
}

func (c *Computer) save(ctx context.Context, next contract.Computer) error {
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := c.store.Set(ctx, computerNamespace, computerKey, raw); err != nil {
		return fmt.Errorf("store the computer id: %w", err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = next
	return nil
}
