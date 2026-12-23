package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/internal/agentsapi"
)

func TestClosedSessionsAreGroupedByWhoStartedThem(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local)
	made := func(id string, ago time.Duration, edit func(*record)) *record {
		var rec record
		rec.ID, rec.Title, rec.Status = id, id, statusClosed
		rec.UpdatedAt = now.Add(-ago)
		rec.CreatedAt = rec.UpdatedAt.Add(-time.Hour)
		if edit != nil {
			edit(&rec)
		}
		return &rec
	}
	const hour, day = time.Hour, 24 * time.Hour
	card := func(n int, step string) func(*record) {
		return func(rec *record) {
			rec.Card = &agentsapi.Card{Board: "fb", BoardTitle: "Shop", ID: "fc" + string(rune('0'+n)), Number: n, Title: "Pay", StepTitle: step}
		}
	}
	recs := []*record{
		made("own", 5*hour, nil),
		made("kid", 5*hour, func(rec *record) { rec.ParentSession = "own" }),
		made("agent", 6*hour, func(rec *record) { rec.StartedBy = "own" }),
		made("loop", 7*hour, func(rec *record) { rec.HandoffFrom = "loop" }),
		made("lost", 8*hour, func(rec *record) { rec.HandoffFrom = "deleted" }),
		made("old", 5*day, nil),
		made("open", hour, func(rec *record) { rec.Status = statusDone }),
		made("qa-old", 9*day, card(1, "QA")),
		made("code", 2*hour, card(2, "Code")),
		made("code-next", hour, func(rec *record) { rec.HandoffFrom = "code" }),
		made("scope", 3*hour, func(rec *record) { rec.Run = &agentsapi.Run{ID: "r1", Title: "Nightly"} }),
		made("report", 2*hour, func(rec *record) { rec.Run = &agentsapi.Run{ID: "r1", Title: "Nightly"} }),
		made("old title", 6*day, func(rec *record) { rec.CronJob, rec.TitleSet = "cj_1", true }),
		made("model title", 3*hour, func(rec *record) { rec.CronJob, rec.Job = "cj_1", &jobMark{Kind: jobCron, Name: "News"} }),
		made("hook", 4*hour, func(rec *record) { rec.Trigger = "tr_1" }),
		made("tidy", 4*hour, func(rec *record) { rec.Job = &jobMark{Kind: jobMemory, Name: "Memory tidy"} }),
	}
	facts := closedFacts{Recs: recs, Cutoff: now.Add(-3 * day), Now: now}
	shape := func(x closedIndex) map[string][]string {
		out := map[string][]string{}
		for _, g := range x.Groups {
			for _, r := range g.Rows {
				for _, e := range r.Entries {
					for _, u := range e.Units {
						out[r.Key] = append(out[r.Key], u.Root.ID)
					}
				}
			}
		}
		return out
	}

	x := indexClosed(facts)

	assert.Equal(t, map[string][]string{
		"closed:":                {"own", "agent", "loop", "lost"},
		"older:":                 {"old"},
		"card:fb/fc2":            {"code", "code-next"},
		"card:fb/fc1":            {"qa-old"},
		"job:graph:Nightly":      {"scope", "report"},
		"job:cron:News":          {"model title", "old title"},
		"job:trigger:tr_1":       {"hook"},
		"job:memory:Memory tidy": {"tidy"},
	}, shape(x))
	total := 0
	for _, g := range x.Groups {
		total += g.Count
	}
	assert.Equal(t, 14, total)
	assert.Equal(t, []string{"closed:board:fb", "card:fb/fc1"}, x.opens("qa-old"))

	facts.Recs = append(facts.Recs, made("qa", time.Minute, card(1, "QA")))
	assert.Equal(t, shape(x)["closed:"], shape(indexClosed(facts))["closed:"])
}
