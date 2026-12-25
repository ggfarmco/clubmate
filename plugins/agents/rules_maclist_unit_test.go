package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/agents/graphs"
	"clubmate/plugins/internal/agentsapi"
)

func TestOtherRunsCountsASourceAsFailedByItsNewestRunWithAResult(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	run := func(id string, hour int, status string, end turnMark) *record {
		rec := &record{ID: id, Status: status}
		rec.CreatedAt = now.Add(time.Duration(hour-24) * time.Hour)
		rec.UpdatedAt = rec.CreatedAt
		rec.CronJob, rec.Job, rec.LastEnd = "cj_1", &jobMark{Kind: jobCron, Name: "Nightly"}, &end
		return rec
	}
	failed := run("a", 1, statusClosed, turnMark{Status: statusError})
	paused := run("b", 2, statusError, turnMark{Status: statusError})
	paused.LimitWait = &limitWait{}
	stopped := run("c", 3, statusDone, turnMark{Status: statusDone, Stopped: true})
	fixed := run("d", 4, statusClosed, turnMark{Status: statusDone})
	step := func(id string) *record {
		rec := run(id, 5, statusClosed, turnMark{Status: statusError})
		rec.CronJob, rec.Job, rec.Run = "", nil, &agentsapi.Run{ID: "r1", Title: "Checks"}
		return rec
	}
	graph := func(cron string) []graphs.RunSnapshot {
		return []graphs.RunSnapshot{{ID: "r1", Title: "Checks", CronJob: cron, Status: "stopped", End: graphs.EndFailed, Nodes: []graphs.SnapshotNode{{Session: "s1"}, {Session: "s2"}}}}
	}
	for name, c := range map[string]struct {
		recs   []*record
		runs   []graphs.RunSnapshot
		cutoff time.Time
		want   int
	}{
		"a closed session that failed":              {recs: []*record{failed}, want: 1},
		"a pause and a manual stop do not clear it": {recs: []*record{failed, paused, stopped}, want: 1},
		"a later success clears it":                 {recs: []*record{failed, paused, stopped, fixed}},
		"it moves to Older":                         {recs: []*record{failed}, cutoff: now},
		"a graph run is one failure":                {recs: []*record{step("s1"), step("s2")}, runs: graph(""), want: 1},
		"a graph of a cron job belongs to that job": {recs: []*record{failed, step("s1"), step("s2")}, runs: graph("cj_1"), want: 1},
	} {
		x := indexClosed(closedFacts{Recs: c.recs, Now: now, Cutoff: c.cutoff})
		assert.Equal(t, c.want, failedSources(macIndexOf(c.recs, x, c.runs).sources), name)
	}
}
