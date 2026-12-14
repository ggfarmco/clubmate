package main

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestPublishesDuringARunCoalesceIntoOneRunAfterIt(t *testing.T) {
	t.Parallel()
	var c coalescer
	var runs atomic.Int32
	release := make(chan struct{})
	publish := func() {
		if runs.Add(1) == 1 {
			<-release
		}
	}
	go c.run("w", publish)
	testutil.Eventually(t, func() bool { return runs.Load() == 1 }, time.Second)

	for range 5 {
		c.run("w", publish)
	}
	c.run("other", publish)
	require.Equal(t, int32(2), runs.Load(), "another workspace's run does not wait for this one")
	close(release)

	testutil.Eventually(t, func() bool { return runs.Load() == 3 }, time.Second)
	testutil.Never(t, func() bool { return runs.Load() > 3 }, 200*time.Millisecond)
}
