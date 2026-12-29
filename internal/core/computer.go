package core

import (
	"cmp"
	"context"
	"crypto/rand"
	"os"
	"strings"
	"sync"

	"clubmate/internal/kv"
	"clubmate/pkg/contract"
)

const (
	computerNamespace  = "core"
	pendingComputerKey = "computer.pending"
	computerKey        = "computer"
	bindingKey         = "computer.binding"
	intentKey          = "computer.intent"
	retiredKey         = "computer.retired"
)

type Computer struct {
	store *kv.Store
	mu    sync.Mutex
	now   contract.Computer
	key   string
	check string
	ready bool
}

func OpenComputer(ctx context.Context, store *kv.Store) (*Computer, error) {
	c := &Computer{store: store, key: pendingComputerKey}
	name, _ := os.Hostname()
	err := store.Update(ctx, func(tx *kv.Tx) error {
		s, err := preflight(tx)
		if err != nil {
			return err
		}
		return pending(tx, s, cmp.Or(s.name, strings.TrimSuffix(name, ".local")), &c.now)
	})
	if err != nil {
		return nil, err
	}
	return c, nil
}

func pending(tx *kv.Tx, s MigrationSnapshot, name string, out *contract.Computer) error {
	ok, err := tx.Read(computerNamespace, pendingComputerKey, out)
	if !ok && err != nil {
		return err
	}
	if ok && (err != nil || out.ID == "") {
		if err := tx.Put(computerNamespace, intentKey, machineIntent{Mode: contract.AdmissionDenied}); err != nil {
			return err
		}
		ok = false
	}
	if ok && out.ID != "" && out.ID != s.CoreID && out.ID != s.RemoteID && out.ID != s.intent.Computer {
		return nil
	}
	*out = contract.Computer{ID: rand.Text(), Name: name}
	return tx.Put(computerNamespace, pendingComputerKey, out)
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
	c.mu.Lock()
	defer c.mu.Unlock()
	if name == "" || name == c.now.Name {
		return c.now, nil
	}
	next := c.now
	next.Name = name
	err := c.store.Update(ctx, func(tx *kv.Tx) error {
		var old contract.Computer
		ok, err := tx.Read(computerNamespace, c.key, &old)
		if err != nil {
			return err
		}
		if !ok || old.ID != next.ID {
			return ErrAdmissionPending
		}
		return tx.Put(computerNamespace, c.key, next)
	})
	if err == nil {
		c.now = next
	}
	return c.now, err
}
