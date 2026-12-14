package main

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeadContextLeavesALandTurnOpen(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tip := range []string{"", "tip"} {
		r := taskRepo{Path: t.TempDir(), State: landRunning, Tip: tip, Base: "base"}

		r.settleLandTurn(ctx, nil)

		assert.Equal(t, landRunning, r.State)
	}
}

func TestCoalescedRunsOnceMoreForCallsDuringARun(t *testing.T) {
	t.Parallel()
	var c coalesced
	var runs, running, overlap atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	done := make(chan struct{})
	go func() {
		c.run(func() {
			if running.Add(1) > 1 {
				overlap.Add(1)
			}
			if runs.Add(1) == 1 {
				close(started)
				<-release
			}
			running.Add(-1)
		})
		close(done)
	}()
	<-started

	for range 5 {
		c.run(func() { runs.Add(1) })
	}
	close(release)
	<-done

	assert.Equal(t, int32(2), runs.Load())
	assert.Zero(t, overlap.Load())
}

func TestLandCheckReadsTheTipOfTheChildWorktreeAgain(t *testing.T) {
	t.Parallel()
	repo := unitRepo(t)
	base := carryGit(t, repo, "rev-parse", "HEAD")
	tree := filepath.Join(repo, ".worktrees", "kid")
	carryGit(t, repo, "worktree", "add", "-q", "-b", "kid", tree)
	ready := kidCommit(t, tree, "a.go")
	carryGit(t, repo, "merge", "-q", "--no-ff", "-m", "land", "kid")
	late := kidCommit(t, tree, "b.go")
	r := taskRepo{Path: repo, Tip: ready, Base: base}

	landed, err := r.landCheck(t.Context(), &record{Worktree: tree})

	require.NoError(t, err)
	assert.False(t, landed)
	assert.Equal(t, late, r.Tip)
}

func kidCommit(t *testing.T, tree, file string) string {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(tree, file), []byte(file+"\n"), 0o600))
	carryGit(t, tree, "add", ".")
	carryGit(t, tree, "commit", "-qm", file)
	return carryGit(t, tree, "rev-parse", "HEAD")
}
