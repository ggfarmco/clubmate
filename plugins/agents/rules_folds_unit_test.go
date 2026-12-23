package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAFoldedGroupCountsEachQuestionOnce(t *testing.T) {
	t.Parallel()
	row := func(id string, edit func(*sessionRow)) sessionRow {
		var rec record
		rec.ID, rec.Status = id, statusRunning
		out := sessionRow{Rec: &rec}
		if edit != nil {
			edit(&out)
		}
		return out
	}
	waits := func(r *sessionRow) { r.Rec.Status = statusWaiting }
	step := func(r *sessionRow) { r.RunNeed = &runNeed{Run: "r1", Request: "q1"} }
	rows := []sessionRow{
		row("own", waits),
		row("parent", waits),
		row("quiet", nil),
		row("scope", step),
		row("build", step),
		row("gated", func(r *sessionRow) { r.GateAsk = &runNeed{Run: "g1", Request: "q1"} }),
	}
	kids := map[string][]sessionRow{
		"parent": {row("child", waits)},
		"quiet":  {row("middle", nil)},
		"middle": {row("deep", waits)},
	}
	assert.Equal(t, map[string]int{"own": 1, "parent and child": 2, "third level": 1, "run of two steps": 1, "gate": 1, "all": 6}, map[string]int{
		"own":              waitsIn(rows[:1], kids),
		"parent and child": waitsIn(rows[1:2], kids),
		"third level":      waitsIn(rows[2:3], kids),
		"run of two steps": waitsIn(rows[3:5], kids),
		"gate":             waitsIn(rows[5:], kids),
		"all":              waitsIn(rows, kids),
	})

	task := func(states ...taskRepo) record {
		rec := record{Task: &taskRecord{Repos: states}}
		rec.ID, rec.Status = "task", statusRunning
		return rec
	}
	failed, asks := taskRepo{Path: "/a", State: landFailed}, taskRepo{Path: "/b", Request: "land"}
	words := func(rec record) []string {
		return []string{repoSummary(rec, 0), needsWords(waitsIn([]sessionRow{{Rec: &rec}}, nil))}
	}
	assert.Equal(t, [][]string{{"1 failed", "1 needs you"}, {"1 needs you", "1 needs you"}, {"2 need you", "2 need you"}}, [][]string{
		words(task(failed)), words(task(asks)), words(task(failed, asks)),
	}, "the row of the session, then the group above it")
}
