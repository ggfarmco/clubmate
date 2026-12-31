package repocache

import (
	"context"
	"os"
	"sync"

	"clubmate/plugins/internal/gitrepo"
)

type Branches struct {
	mu    sync.Mutex
	names map[string]map[string]string
}

func (c *Branches) Name(ctx context.Context, workspace, root string) string {
	c.mu.Lock()
	name, ok := c.names[workspace][root]
	c.mu.Unlock()
	if ok {
		return name
	}
	if _, err := os.Stat(root); err != nil {
		return ""
	}
	name, err := gitrepo.Branch(ctx, root)
	if err != nil {
		if _, repo := gitrepo.RepoRoot(root); repo {
			return ""
		}
	}
	c.mu.Lock()
	if c.names == nil {
		c.names = map[string]map[string]string{}
	}
	if c.names[workspace] == nil {
		c.names[workspace] = map[string]string{}
	}
	c.names[workspace][root] = name
	c.mu.Unlock()
	return name
}

func Label(name string) string {
	if gitrepo.Detached(name) {
		return "detached · " + gitrepo.DetachedCommit(name)
	}
	return name
}

func (c *Branches) Reset(workspace string) {
	c.mu.Lock()
	delete(c.names, workspace)
	c.mu.Unlock()
}
