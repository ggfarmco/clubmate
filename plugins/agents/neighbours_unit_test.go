package main

import (
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/plugins/internal/gitrepo"
)

func TestLandingCacheKeepsOneEntryPerLander(t *testing.T) {
	t.Parallel()
	a := &app{}
	a.rememberLanding(landGateArgs{Session: "agt_1", Old: "o1", Tree: "t"}, landTold{lander: "agt_1"})
	a.rememberLanding(landGateArgs{Session: "agt_1", Old: "o2", Tree: "t"}, landTold{lander: "agt_1"})
	a.rememberLanding(landGateArgs{Session: "agt_2", Old: "o1", Tree: "t"}, landTold{lander: "agt_2"})
	assert.Len(t, a.overlapCache.landing, 2)
	assert.Contains(t, a.overlapCache.landing, landingKey(landGateArgs{Session: "agt_1", Old: "o2", Tree: "t"}))
}

func TestNeighboursCheckLandedOnlyForSharedFilesOnce(t *testing.T) {
	t.Parallel()
	a := &app{registry: newRegistry()}
	var mu sync.Mutex
	var checked []string
	c := &a.overlapCache
	c.landedCheck = func(_ context.Context, _, tip, _ string) bool {
		mu.Lock()
		defer mu.Unlock()
		checked = append(checked, tip)
		return tip == "landed"
	}
	kept := map[string]touched{}
	files := map[string]string{"shared": "a.go", "landed": "a.go", "apart": "b.go"}
	for id, file := range files {
		a.sessions[id] = newSession(record{ID: id, Status: statusRunning, Worktree: t.TempDir()}, nil, true, nil)
		kept[id] = touched{at: time.Now(), ok: true, primary: "/repo", real: "/w/" + id, branch: id, def: "main", base: "main", head: id, baseTip: "tip", files: []string{file}}
	}
	self := touched{primary: "/repo", real: "/w/self", branch: "self", base: "main"}

	for range 2 {
		var set overlapSet
		for id := range files {
			set.recs, set.touched = append(set.recs, a.sessions[id].snapshot()), append(set.touched, kept[id])
		}
		got := a.neighboursIn(t.Context(), set, "self", self, []string{"a.go"})
		assert.Len(t, got, 1)
		assert.Equal(t, "shared", got[0].id)
	}
	assert.ElementsMatch(t, []string{"shared", "landed"}, checked)
}

func overlapTrees(t *testing.T, a *app, names ...string) (string, map[string]*atomic.Int32) {
	t.Helper()
	repo := unitRepo(t)
	t.Cleanup(a.overlapCache.leads.Wait)
	runs := map[string]*atomic.Int32{}
	a.branches.names, a.baseCache.bases = map[string]map[string]string{"w": {}}, map[string]map[string]string{"w": {}}
	for _, name := range names {
		tree := filepath.Join(repo, ".worktrees", name)
		for _, args := range [][]string{{"-C", repo, "worktree", "add", "-q", "-b", name, tree}} {
			out, err := exec.Command("git", args...).CombinedOutput()
			require.NoError(t, err, string(out))
		}
		require.NoError(t, os.WriteFile(filepath.Join(tree, "a.go"), []byte(name), 0o600))
		a.sessions[name] = newSession(record{ID: name, Workspace: "w", Status: statusRunning, Worktree: tree}, nil, true, nil)
		a.branches.names["w"][tree], a.baseCache.bases["w"][tree+"\x00"+name] = name, ""
		runs[tree] = &atomic.Int32{}
	}
	a.overlapCache.viewAge = time.Hour
	a.overlapCache.touchedOf = func(ctx context.Context, tree, base string) (gitrepo.Touched, error) {
		runs[tree].Add(1)
		return gitrepo.TouchedFiles(ctx, tree, base)
	}
	return repo, runs
}

func TestTouchedFilesRunsOnceForConcurrentCallers(t *testing.T) {
	t.Parallel()
	c := &overlapCache{}
	started, release := make(chan struct{}), make(chan struct{})
	var runs atomic.Int32
	go c.shared(t.Context(), treeSlot{real: "/w/one"}, touchedKey{}, true, func(context.Context) touched {
		runs.Add(1)
		close(started)
		<-release
		return touched{at: time.Now(), ok: true}
	})
	<-started
	got := make(chan touched, 1)
	go func() {
		got <- c.shared(t.Context(), treeSlot{real: "/w/one"}, touchedKey{}, true, func(context.Context) touched {
			runs.Add(1)
			return touched{}
		})
	}()

	testutil.Never(t, func() bool { return runs.Load() > 1 || len(got) > 0 }, 200*time.Millisecond)
	close(release)

	var res touched
	testutil.Eventually(t, func() bool {
		select {
		case res = <-got:
			return true
		default:
			return false
		}
	}, time.Second)
	assert.True(t, res.ok)
	assert.EqualValues(t, 1, runs.Load())
}

func TestTouchedFilesOutlivesTheCallersTimeLimit(t *testing.T) {
	t.Parallel()
	c := &overlapCache{}
	release := make(chan struct{})
	var runs atomic.Int32
	compute := func(context.Context) touched {
		runs.Add(1)
		<-release
		return touched{at: time.Now(), ok: true}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	assert.False(t, c.shared(ctx, treeSlot{real: "/w/one"}, touchedKey{}, true, compute).ok)
	close(release)

	testutil.Eventually(t, func() bool { return c.shared(t.Context(), treeSlot{real: "/w/one"}, touchedKey{}, true, compute).ok }, time.Second)
	assert.EqualValues(t, 1, runs.Load())
}

func TestTouchedFilesOfASessionPrunedMeanwhileAreNotKept(t *testing.T) {
	t.Parallel()
	a := &app{registry: newRegistry()}
	c := &a.overlapCache
	started, release := make(chan struct{}), make(chan struct{})
	gone := treeSlot{real: "/w/gone"}
	go c.shared(t.Context(), gone, touchedKey{}, true, func(context.Context) touched {
		close(started)
		<-release
		return touched{at: time.Now(), ok: true}
	})
	<-started

	a.pruneOverlaps()
	close(release)
	c.leads.Wait()

	c.mu.Lock()
	defer c.mu.Unlock()
	assert.NotContains(t, c.touched, gone)
}

func TestRefreshOverlapsDropsGoneSessions(t *testing.T) {
	t.Parallel()
	a := &app{registry: newRegistry(), uiState: newUIState()}
	a.goneWorkspaces["w"] = true
	repo, _ := overlapTrees(t, a, "one")
	real := treeKey(filepath.Join(repo, ".worktrees", "one"))
	open, old, gone := treeSlot{real: real}, treeSlot{real: real, key: touchedKey{head: "old"}}, treeSlot{real: "/w/gone"}
	c := &a.overlapCache
	c.overlaps = map[string]overlapsAt{"one": {}, "gone": {}}
	c.touched = map[treeSlot]touched{open: {at: time.Now()}, old: {at: time.Now().Add(-touchedMaxAge)}, gone: {at: time.Now()}}
	c.landed = map[string]landedMark{"one": {}, "gone": {}}
	c.landing = map[string]landTold{"k1": {lander: "one"}, "k2": {lander: "gone"}}

	a.refreshOverlaps("w")

	assert.Equal(t, []string{"one"}, slices.Sorted(maps.Keys(c.overlaps)))
	assert.Contains(t, c.touched, open)
	assert.NotContains(t, c.touched, old)
	assert.NotContains(t, c.touched, gone)
	assert.Equal(t, []string{"one"}, slices.Sorted(maps.Keys(c.landed)))
	assert.Equal(t, []string{"k1"}, slices.Sorted(maps.Keys(c.landing)))
}
