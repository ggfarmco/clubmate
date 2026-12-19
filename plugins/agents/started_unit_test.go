package main

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"clubmate/internal/testutil"
)

func TestStartedIsPublishedOnlyAfterTheSetupSucceeds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		err  error
	}{{"succeeds", nil}, {"fails", errors.New("no worktree")}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var published atomic.Int32
			a := &app{host: scriptedHost(t, func(method, _ string) any {
				if method == "bus.publish" {
					published.Add(1)
				}
				return map[string]any{}
			})}
			ready := newSetup(worktreeNewArgs{})
			done := make(chan struct{})
			go func() {
				defer close(done)
				a.publishStarted(record{ID: "agt_1", Workspace: "ws"}, ready)
			}()

			testutil.Never(t, func() bool { return published.Load() != 0 }, testutil.Timeout(300*time.Millisecond))
			ready.finish(tc.err)
			<-done

			assert.Equal(t, tc.err == nil, published.Load() == 1)
		})
	}
}
