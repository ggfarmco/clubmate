package neighbours

import (
	"context"
	"maps"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/parallel"
)

const (
	// Workers is how many worktrees are read at the same time.
	Workers = 8

	compareLimit = 2 * time.Minute
)

// Cache keeps what git said about the open worktrees, the overlaps that the session list shows, and the landings that are not done yet.
type Cache struct {
	ages      ages
	treesOf   func(ctx context.Context, top string) ([]gitrepo.Worktree, error)
	touchedOf func(ctx context.Context, worktree, base string) (gitrepo.Touched, error)
	landedIn  func(ctx context.Context, repo, tip, base string) bool

	mu       sync.Mutex
	views    map[string]*repoView
	moved    map[string]treeMove
	touched  map[treeSlot]Touched
	flights  map[treeSlot]*flight
	landed   map[string]landedMark
	overlaps map[string][]Entry
	busy     map[string]bool
	passed   map[string]time.Time
	landings map[LandKey]Landing
}

type treeSlot struct {
	tree string
	key  stateKey
}

type treeMove struct {
	count uint64
	at    time.Time
}

// flight is a comparison that runs for all who wait for it. gone says that no open session works in the worktree any more.
type flight struct {
	done chan struct{}
	t    Touched
	ok   bool
	gone bool
}

type landedMark struct {
	key    string
	landed bool
}

// LandKey names one try of a session to land.
type LandKey struct {
	Lander string
	Old    string
	Tree   string
}

// Landing is what the gate found and git.land has not confirmed yet: the overlap of the session that owns the worktree, and the pairs that the lander is told.
type Landing struct {
	Owner   string
	Overlap []Entry
	Keys    []string
}

// New takes how long the changed files of a worktree count. Zero compares them again each time.
func New(touchedAge time.Duration) *Cache {
	return &Cache{
		ages:      agesFor(touchedAge),
		treesOf:   gitrepo.Worktrees,
		touchedOf: gitrepo.TouchedFiles,
		landedIn:  gitrepo.LandedIn,
		views:     map[string]*repoView{},
		moved:     map[string]treeMove{},
		touched:   map[treeSlot]Touched{},
		flights:   map[treeSlot]*flight{},
		landed:    map[string]landedMark{},
		overlaps:  map[string][]Entry{},
		busy:      map[string]bool{},
		passed:    map[string]time.Time{},
		landings:  map[LandKey]Landing{},
	}
}

// Moved says that a tool ran in the worktree, so its files can be other ones now. The worktree is a TreeKey.
func (c *Cache) Moved(worktree string) {
	if worktree == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.moved[worktree] = treeMove{count: c.moved[worktree].count + 1, at: time.Now()}
}

// Compare reads the changed files of each session that can be a neighbour or have one. states goes with sessions by index.
func (c *Cache) Compare(ctx context.Context, sessions []Session, states []State) Set {
	set := make(Set, len(sessions))
	for i, s := range sessions {
		set[i] = Member{Session: s, State: states[i]}
	}
	touched := make([]Touched, len(set))
	parallel.ForEach(len(set), Workers, func(i int) {
		if st := states[i]; st.OnBranch() || set.Pairs(st) {
			touched[i] = c.Touched(ctx, st, false)
		}
	})
	for i, t := range touched {
		set[i].Touched = t
	}
	return set
}

// Touched gives the changed files of a worktree. With exact a tool call since the last comparison counts at once, without it only after a while.
func (c *Cache) Touched(ctx context.Context, st State, exact bool) Touched {
	if !st.OK {
		return Touched{}
	}
	slot := treeSlot{st.Tree, st.key.git()}
	for {
		t, f, started := c.look(slot, st, exact)
		if f == nil {
			return t
		}
		select {
		case <-f.done:
			if started || f.ok && c.ages.fresh(f.t, st.key, exact, time.Now()) {
				return f.t
			}
		case <-ctx.Done():
			return Touched{}
		}
	}
}

// look gives a fresh answer or the flight to wait for, which it starts when none runs.
func (c *Cache) look(slot treeSlot, st State, exact bool) (t Touched, f *flight, started bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if t, ok := c.touched[slot]; ok && c.ages.fresh(t, st.key, exact, time.Now()) {
		return t, nil, false
	}
	if f, busy := c.flights[slot]; busy {
		return Touched{}, f, false
	}
	f = &flight{done: make(chan struct{})}
	c.flights[slot] = f
	go c.fly(slot, f, st)
	return Touched{}, f, true
}

// fly has its own time limit: a caller that leaves does not stop it, so a slow worktree is compared once.
func (c *Cache) fly(slot treeSlot, f *flight, st State) {
	defer close(f.done)
	ctx, cancel := context.WithTimeout(pluginsdk.Own("compare the open worktrees"), compareLimit)
	defer cancel()
	f.t = c.compare(ctx, st)
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.flights, slot)
	if f.ok = ctx.Err() == nil; f.ok && !f.gone {
		c.touched[slot] = f.t
	}
}

func (c *Cache) compare(ctx context.Context, st State) Touched {
	t := Touched{Work: st.Work, at: time.Now(), key: st.key}
	got, err := c.touchedOf(ctx, st.path, st.Base)
	if err != nil {
		return t
	}
	t.OK, t.mergeBase, t.Files, t.untracked = true, got.MergeBase, got.Files, got.Untracked
	if t.Branch != "" && st.key.head != got.MergeBase {
		t.head, t.baseTip = st.key.head, st.key.baseTip
	}
	return t
}

// Neighbours finds who in the set changes the files too. work is where self changes them.
func (c *Cache) Neighbours(ctx context.Context, set Set, self Session, work Work, files []string) []Neighbour {
	found := set.candidates(self, work, files)
	landed := make([]bool, len(found))
	parallel.ForEach(len(found), Workers, func(i int) { landed[i] = c.isLanded(ctx, found[i].ID, found[i].touched) })
	return unlanded(found, landed)
}

func (c *Cache) isLanded(ctx context.Context, id string, t Touched) bool {
	if t.head == "" || t.baseTip == "" {
		return false
	}
	key := t.head + keySep + t.baseTip
	c.mu.Lock()
	kept := c.landed[id]
	c.mu.Unlock()
	if kept.key == key {
		return kept.landed
	}
	landed := c.landedIn(ctx, t.Repo, t.head, t.baseTip)
	if ctx.Err() != nil {
		return landed
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.landed[id] = landedMark{key: key, landed: landed}
	return landed
}

// Listed gives the kept overlaps of the sessions and runs no git. With refresh the caller must find them again and then call Passed; nobody else is asked to until then.
func (c *Cache) Listed(workspace string, ids []string) (lists map[string][]Entry, refresh bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	lists = make(map[string][]Entry, len(ids))
	stale := c.ages.listStale(c.passed[workspace], time.Now())
	for _, id := range ids {
		list, ok := c.overlaps[id]
		lists[id] = list
		stale = stale || !ok
	}
	if !stale || c.busy[workspace] {
		return lists, false
	}
	c.busy[workspace] = true
	return lists, true
}

// Keep stores the neighbours of a session for Listed and says whether they are other ones than before.
func (c *Cache) Keep(id string, ns []Neighbour) (changed bool) {
	list := clipEntries(Entries(ns))
	c.mu.Lock()
	defer c.mu.Unlock()
	old := c.overlaps[id]
	c.overlaps[id] = list
	return !sameEntries(old, list)
}

// Passed ends a refresh that Listed asked for. started is when it began to read.
func (c *Cache) Passed(workspace string, started time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.busy, workspace)
	c.passed[workspace] = started
}

// Remember keeps a landing until git.land reports the commit. An earlier try of the same lander is dropped.
func (c *Cache) Remember(key LandKey, l Landing) {
	c.mu.Lock()
	defer c.mu.Unlock()
	maps.DeleteFunc(c.landings, func(k LandKey, _ Landing) bool { return k.Lander == key.Lander })
	c.landings[key] = l
}

func (c *Cache) Take(key LandKey) (Landing, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, ok := c.landings[key]
	delete(c.landings, key)
	return l, ok
}

// Landers lists the sessions whose landing is not done yet.
func (c *Cache) Landers() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for key := range c.landings {
		out = append(out, key.Lander)
	}
	return out
}

// Prune forgets what belongs to no open session and the landings of the landers that are gone. open has the worktree of each open session.
func (c *Cache) Prune(open map[string]string, gone map[string]bool) {
	trees := map[string]bool{}
	for _, worktree := range open {
		trees[treeKey(worktree)] = true
	}
	now := time.Now()
	closed := func(id string) bool { _, ok := open[id]; return !ok }
	c.mu.Lock()
	defer c.mu.Unlock()
	maps.DeleteFunc(c.overlaps, func(id string, _ []Entry) bool { return closed(id) })
	maps.DeleteFunc(c.landed, func(id string, _ landedMark) bool { return closed(id) })
	maps.DeleteFunc(c.touched, func(slot treeSlot, t Touched) bool {
		return !trees[slot.tree] || now.Sub(t.at) >= c.ages.touched
	})
	for slot, f := range c.flights {
		f.gone = f.gone || !trees[slot.tree]
	}
	maps.DeleteFunc(c.moved, func(tree string, _ treeMove) bool { return !trees[tree] })
	maps.DeleteFunc(c.views, func(_ string, v *repoView) bool { return !c.ages.viewKept(v.at, now) })
	maps.DeleteFunc(c.landings, func(key LandKey, _ Landing) bool { return gone[key.Lander] })
}
