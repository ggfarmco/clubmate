package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

// A session that waits for its limit has Hand off in the header and beside Continue now. Two buttons with one id close the page.
func TestThePageOfASessionThatWaitsForItsLimitOpens(t *testing.T) {
	t.Parallel()
	rec := record{coreSection: coreSection{ID: "agt_1", Status: statusError}}
	rec.LimitWait = &limitWait{At: time.Now().Add(time.Hour)}
	_, err := sdui.CompileScreen(sdui.Screen{Tree: header(screen{View: transcriptView{Session: rec}})}, func(string) bool { return true }, sdui.NewParseCache(8))
	require.NoError(t, err)
}
