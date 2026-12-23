package main_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestDocsQueuedByACutOffTurnShowAfterRestart(t *testing.T) {
	t.Parallel()
	g := startGatedDocs(t, nil)
	require.Equal(t, queuedNote, g.agentDoc(t, "docs.open"))
	testutil.Eventually(t, func() bool { return g.queued(t) }, wait)

	g.restartPlugin(t, g.ws)

	testutil.Eventually(t, func() bool { return g.shown(t, "docs.opened") }, wait)
}
