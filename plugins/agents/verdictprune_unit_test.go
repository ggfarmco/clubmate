package main

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVerdictsOfPendingLandingsAreReferenced(t *testing.T) {
	t.Parallel()
	a := &app{registry: newRegistry()}
	logs := t.TempDir()
	rec := record{ID: "lander", LandReviews: []landReview{{Old: "o1", Tree: "t1", ReqOld: "o2", ReqTree: "t2"}}}
	a.sessions[rec.ID] = newSession(rec, newEventLog(filepath.Join(logs, rec.ID+".jsonl")), true, func(string, bool) {})
	a.queues.byID = map[string]*landQueue{"q": {Entries: []queueEntry{{Old: "o3", Tree: "t3"}}}}

	refs := a.liveVerdictRefs()

	require.Len(t, refs.pairs, 3)
	assert.True(t, refs.pairs["o1-t1"] && refs.pairs["o2-t2"] && refs.pairs["o3-t3"])
}
