package graphs

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type runNeedsArgs struct {
	Runs []runNeed `json:"runs"`
}

func TestFeedNeedsAfterRestartClearsStaleEntries(t *testing.T) {
	a, core, _, _ := stepApp(t)
	a.resync = true
	a.touch("ws1")
	a.flush(t.Context())
	feeds := called(core, "fake.needs")
	require.Len(t, feeds, 1)
	assert.JSONEq(t, `{"runs":[]}`, string(feeds[0]))
}
