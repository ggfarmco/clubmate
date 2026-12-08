package main

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

	"clubmate/plugins/internal/gitrepo"
)

const (
	folderRefreshAfter = 5 * time.Second
	folderMaxAge       = 10 * time.Minute
	folderReadLimit    = 30 * time.Second
)

type folderEntry struct {
	folder     *gitrepo.Folder
	at         time.Time
	refreshing bool
}

type folderCache struct {
	mu      sync.Mutex
	entries map[string]folderEntry
	primary map[string]string
	open    func(ctx context.Context, repo string) (*gitrepo.Folder, error)
}

func (c *folderCache) opener() func(ctx context.Context, repo string) (*gitrepo.Folder, error) {
	if c.open != nil {
		return c.open
	}
	return gitrepo.OpenFolder
}

func (c *folderCache) fresh(ctx context.Context, repo string) (*gitrepo.Folder, error) {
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

func (c *folderCache) get(ctx context.Context, repo string) (*gitrepo.Folder, error) {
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

func (c *folderCache) refresh(repo string) {
	ctx, cancel := context.WithTimeout(context.Background(), folderReadLimit)
	defer cancel()
	_, _ = c.fresh(ctx, repo)
}

func (c *folderCache) warm(repos []string) {
	for _, repo := range repos {
		c.refresh(repo)
	}
}

func (c *folderCache) member(ctx context.Context, repos []string, dir string) bool {
	for _, read := range []func(context.Context, string) (*gitrepo.Folder, error){c.get, c.fresh} {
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

func (c *folderCache) primaryOf(ctx context.Context, worktree string) string {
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
	primary, err := primaryRead(ctx, worktree)
	if err != nil || primary == "" {
		return primary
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

func (a *app) warmFolders(workspaceID string) {
	ctx, cancel := context.WithTimeout(context.Background(), folderReadLimit)
	defer cancel()
	p, err := a.host.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return
	}
	a.folders.warm(p.Paths())
}
