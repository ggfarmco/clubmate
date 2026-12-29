package repocache

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
)

const (
	folderRefreshAfter = 5 * time.Second
	folderMaxAge       = 10 * time.Minute
	ReadLimit          = 30 * time.Second
)

type folderEntry struct {
	folder     *gitrepo.Folder
	at         time.Time
	refreshing bool
}

type Folders struct {
	mu      sync.Mutex
	entries map[string]folderEntry
	primary map[string]string
	owners  map[string]*Owners
	Open    func(ctx context.Context, repo string) (*gitrepo.Folder, error)
}

func ReadPrimary(ctx context.Context, worktree string) (string, error) {
	f, err := gitrepo.OpenFolder(ctx, worktree)
	switch {
	case errors.Is(err, gitrepo.ErrNotRepo):
		return "", nil
	case err != nil:
		return "", err
	case len(f.Trees) == 0:
		return "", nil
	}
	return f.Trees[0].Real, nil
}

func (c *Folders) opener() func(ctx context.Context, repo string) (*gitrepo.Folder, error) {
	if c.Open != nil {
		return c.Open
	}
	return gitrepo.OpenFolder
}

func (c *Folders) fresh(ctx context.Context, repo string) (*gitrepo.Folder, error) {
	f, err := c.opener()(ctx, repo)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		delete(c.entries, repo)
		return nil, err
	}
	if c.entries == nil {
		c.entries = map[string]folderEntry{}
	}
	c.entries[repo] = folderEntry{folder: f, at: time.Now()}
	return f, nil
}

func (c *Folders) Get(ctx context.Context, repo string) (*gitrepo.Folder, error) {
	c.mu.Lock()
	e, ok := c.entries[repo]
	age := time.Since(e.at)
	if ok && age < folderMaxAge {
		if age >= folderRefreshAfter && !e.refreshing {
			e.refreshing = true
			c.entries[repo] = e
			go c.refresh(repo)
		}
		c.mu.Unlock()
		return e.folder, nil
	}
	c.mu.Unlock()
	return c.fresh(ctx, repo)
}

func (c *Folders) refresh(repo string) {
	ctx, cancel := context.WithTimeout(pluginsdk.Own("read the folders of a repo"), ReadLimit)
	defer cancel()
	_, _ = c.fresh(ctx, repo)
}

func (c *Folders) Warm(repos []string) {
	for _, repo := range repos {
		c.refresh(repo)
	}
}

func (c *Folders) Member(ctx context.Context, repos []string, dir string) bool {
	for _, read := range []func(context.Context, string) (*gitrepo.Folder, error){c.Get, c.fresh} {
		for _, repo := range repos {
			if f, err := read(ctx, repo); err == nil {
				if _, ok := f.Member(dir); ok {
					return true
				}
			}
		}
	}
	return false
}

func (c *Folders) PrimaryOf(ctx context.Context, worktree string) string {
	top, ok := gitrepo.RepoRoot(worktree)
	if !ok {
		return ""
	}
	c.mu.Lock()
	primary, known := c.primary[top]
	c.mu.Unlock()
	if known {
		return primary
	}
	if primary, known = gitrepo.PrimaryRoot(top); !known {
		read, err := ReadPrimary(ctx, worktree)
		if err != nil || read == "" {
			return read
		}
		primary = read
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.primary == nil {
		c.primary = map[string]string{}
	}
	maps.DeleteFunc(c.primary, func(tree, _ string) bool {
		_, err := os.Lstat(filepath.Join(tree, ".git"))
		return errors.Is(err, fs.ErrNotExist)
	})
	c.primary[top] = primary
	return primary
}
