package neighbours

import (
	"cmp"
	"context"
	"os"
	"sync"
	"time"

	"clubmate/plugins/internal/gitrepo"
)

// repoView is one reading of the worktrees of a repo, shared by all sessions of the repo.
type repoView struct {
	at    time.Time
	top   string
	built sync.Once
	bad   bool
	trees []gitrepo.Worktree
	def   string

	tipMu sync.Mutex
	tips  map[string]string
}

// Place is the worktree of a session, found in the list of its repo.
type Place struct {
	view  *repoView
	tree  gitrepo.Worktree
	moves uint64
}

// TreeKey keeps the root of the worktree in which a session works, so a tool call does not look for it again.
type TreeKey struct {
	mu       sync.Mutex
	worktree string
	key      string
}

func (k *TreeKey) Of(worktree string) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.key == "" || k.worktree != worktree {
		k.worktree, k.key = worktree, treeKey(worktree)
	}
	return k.key
}

func treeKey(worktree string) string {
	if worktree == "" {
		return ""
	}
	top, _ := gitrepo.RepoRoot(gitrepo.Canonical(worktree))
	return top
}

// Place finds the worktree of a folder. repo is its main checkout, or empty when it is not known. The worktree of a land gate is no place.
func (c *Cache) Place(ctx context.Context, folder, repo string, exact bool) (Place, bool) {
	if _, err := os.Stat(folder); err != nil {
		return Place{}, false
	}
	real := gitrepo.Canonical(folder)
	top, ok := gitrepo.RepoRoot(real)
	if !ok {
		return Place{}, false
	}
	v, moves := c.view(ctx, cmp.Or(repo, top), top, exact)
	tree := gitrepo.Longest(v.trees, real)
	if tree == nil || (&gitrepo.Folder{Trees: v.trees}).GateTree(*tree) {
		return Place{}, false
	}
	return Place{view: v, tree: *tree, moves: moves}, true
}

// State reads the signs of a change. An empty base means the default branch.
func (p Place) State(ctx context.Context, base string) State {
	base = cmp.Or(base, p.view.def)
	if base == "" {
		return State{}
	}
	return State{
		Work: Work{Repo: p.view.trees[0].Real, Tree: p.tree.Real, Branch: p.tree.Branch, Default: p.view.def, Base: base},
		OK:   true,
		path: p.tree.Path,
		key: stateKey{
			head: p.tree.Head, branch: p.tree.Branch, base: base, baseTip: p.view.tip(ctx, base),
			index: gitrepo.IndexStamp(p.tree.Path), moves: p.moves,
		},
	}
}

func (c *Cache) view(ctx context.Context, top, worktree string, exact bool) (*repoView, uint64) {
	c.mu.Lock()
	m := c.moved[worktree]
	v, now := c.views[top], time.Now()
	if v == nil || v.bad || !c.ages.viewFresh(v.at, m.at, exact, now) {
		v = &repoView{at: now, top: top}
		c.views[top] = v
	}
	c.mu.Unlock()
	v.built.Do(func() { c.read(ctx, v) })
	return v, m.count
}

func (c *Cache) read(ctx context.Context, v *repoView) {
	trees, err := c.treesOf(ctx, v.top)
	def := ""
	if err == nil && len(trees) > 0 {
		def, _ = gitrepo.DefaultBranch(ctx, v.top)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	v.trees, v.def, v.bad = trees, def, err != nil || len(trees) == 0
	if v.bad {
		return
	}
	for _, t := range trees {
		if cur := c.views[t.Real]; t.Real != v.top && (cur == nil || cur.at.Before(v.at)) {
			c.views[t.Real] = v
		}
	}
}

func (v *repoView) tip(ctx context.Context, base string) string {
	v.tipMu.Lock()
	defer v.tipMu.Unlock()
	if tip, ok := v.tips[base]; ok {
		return tip
	}
	tip, _ := gitrepo.ResolveCommit(ctx, v.top, base)
	if ctx.Err() != nil {
		return tip
	}
	if v.tips == nil {
		v.tips = map[string]string{}
	}
	v.tips[base] = tip
	return tip
}
