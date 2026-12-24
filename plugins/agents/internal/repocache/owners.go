package repocache

import (
	"os"
	"sync"
)

type Owner struct {
	At     int
	Same   bool
	exists bool
}

type Owners struct {
	key string
	mu  sync.Mutex
	by  map[string]Owner
}

func (c *Folders) Owners(workspace, key string) *Owners {
	c.mu.Lock()
	defer c.mu.Unlock()
	if o := c.owners[workspace]; o != nil && o.key == key {
		return o
	}
	if c.owners == nil {
		c.owners = map[string]*Owners{}
	}
	o := &Owners{key: key, by: map[string]Owner{}}
	c.owners[workspace] = o
	return o
}

func (c *Folders) ResetOwners(workspace string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.owners, workspace)
}

func (o *Owners) Of(worktree string, find func() (owner Owner, sure bool)) Owner {
	_, err := os.Lstat(worktree)
	exists := err == nil
	o.mu.Lock()
	owner, known := o.by[worktree]
	o.mu.Unlock()
	if known && owner.exists == exists {
		return owner
	}
	owner, sure := find()
	if owner.exists = exists; sure {
		o.mu.Lock()
		o.by[worktree] = owner
		o.mu.Unlock()
	}
	return owner
}
