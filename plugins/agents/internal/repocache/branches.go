package repocache

import (
	"context"
	"os"
	"strings"
	"sync"

	"clubmate/plugins/internal/gitrepo"
)

const detachedPrefix = "(detached "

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

func Detached(name string) bool {
	return strings.HasPrefix(name, detachedPrefix)
}

func Label(name string) string {
	if sha, ok := strings.CutPrefix(name, detachedPrefix); ok {
		return "detached · " + strings.TrimSuffix(sha, ")")
	}
	return name
}

func (c *Branches) Reset(workspace string) {
	c.mu.Lock()
	delete(c.names, workspace)
	c.mu.Unlock()
}
