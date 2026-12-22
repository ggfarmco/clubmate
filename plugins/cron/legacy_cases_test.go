package main

import (
	"encoding/json"
	"time"

	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/automation"
)

type sidebarCase struct {
	name     string
	jobs     []*Job
	stored   string
	selected string
}

type mainCase struct {
	name     string
	job      *Job
	jobs     []*Job
	titles   map[string]string
	statuses map[string]string
	open     automation.Open
	runs     automation.RunsView
	draft    draft
	cat      agentpick.Catalog
}

var goldenNow = time.Date(2026, 10, 30, 7, 0, 0, 0, time.UTC)

func goldenJobs() (daily, paused, history, missed, fresh *Job) {
	now := goldenNow
	daily = &Job{Item: automation.Item{ID: "cj_a", Name: "a", Enabled: true, Command: "notify.post", Args: json.RawMessage(`{"message":"hi"}`)}, Schedule: Schedule{Cron: "0 9 * * *", Timezone: "UTC"}, NextRun: now.Add(2 * time.Hour)}
	paused = &Job{
		Item: automation.Item{
			ID:        "cj_b",
			Name:      "b",
			Command:   "notify.post",
			LastError: "boom",
			History: []Run{
				{At: now.Add(-time.Minute), Status: automation.StatusError},
				{At: now.Add(-2 * time.Minute), Status: automation.StatusOK},
			},
		},
		Schedule: Schedule{Every: "1m", Timezone: "UTC"},
	}
	history = &Job{
		Item: automation.Item{
			ID:      "cj_c",
			Name:    "c",
			Owner:   "agt_1",
			Command: agentNewCommand,
			Paused:  []automation.Span{{From: now}},
			History: []Run{
				{At: now.Add(time.Minute), Status: automation.StatusSkipped, Reason: automation.ReasonInFlight},
				{At: now, Status: automation.StatusOK, Result: `{"session":"agt_2"}`},
				{At: now.Add(2 * time.Minute), Status: automation.StatusError, Reason: "boom"},
				{At: now.Add(3 * time.Minute), Status: automation.StatusOK, Result: `{"session":"agt_2"}`},
				{At: now.Add(4 * time.Minute), Status: automation.StatusOK, Result: `{"session":"agt_2"}`},
			},
		},
		Schedule: Schedule{Every: "1m", Timezone: "UTC"},
	}
	missed = &Job{
		Item: automation.Item{
			ID:      "cj_d",
			Name:    "Nightly",
			Enabled: true,
			Command: agentNewCommand,
			Args:    json.RawMessage(`{"prompt":"Run govulncheck","branch":"vuln"}`),
			History: []Run{
				{At: now.Add(-48 * time.Hour), Status: automation.StatusOK},
				{At: now.Add(-11 * time.Hour), Status: automation.StatusSkipped, Reason: reasonMissed},
			},
		},
		Missed:   missedSkip,
		Schedule: Schedule{Cron: "0 3 * * *", Timezone: "UTC"},
		NextRun:  now.Add(13 * time.Hour),
	}
	fresh = &Job{Item: automation.Item{ID: "cj_e", Name: "e", Enabled: true, Command: "github.ci"}, Schedule: Schedule{At: now.Add(30 * time.Hour), Timezone: "UTC"}, NextRun: now.Add(30 * time.Hour)}
	return daily, paused, history, missed, fresh
}

func sidebarCases() []sidebarCase {
	daily, paused, _, _, fresh := goldenJobs()
	jobs := []*Job{daily, paused, fresh}
	return []sidebarCase{
		{name: "sidebar-default", jobs: jobs, selected: daily.ID},
		{name: "sidebar-stored", jobs: jobs, stored: paused.ID, selected: paused.ID},
		{name: "sidebar-help", jobs: jobs, stored: automation.HelpID, selected: automation.HelpID},
		{name: "sidebar-empty", selected: automation.HelpID},
	}
}

func mainCases() []mainCase {
	daily, paused, history, missed, fresh := goldenJobs()
	jobs := []*Job{daily, paused, history, missed, fresh}
	titles := map[string]string{"agt_1": "Orchestrator", "agt_2": "Child", "notify.post": "Post a notification", "github.ci": "Check CI status"}
	statuses := map[string]string{"agt_1": "idle", "agt_2": "running"}
	groups := automation.RunsView{Selected: automation.RunID(history.History[3]), Expanded: map[string]bool{}}
	return []mainCase{
		{name: "main-help", jobs: jobs},
		{name: "main-help-empty"},
		{name: "main-job", job: daily, jobs: jobs, titles: titles, statuses: statuses},
		{name: "main-paused", job: paused, jobs: jobs, titles: titles, statuses: statuses},
		{name: "main-history", job: history, jobs: jobs, titles: titles, statuses: statuses, runs: groups, open: automation.Open{RunJSON: true}},
		{name: "main-missed", job: missed, jobs: jobs, titles: titles, statuses: statuses},
		{name: "main-fresh", job: fresh, jobs: jobs, titles: titles, statuses: statuses, open: automation.Open{JSON: true}},
		{name: "main-edit", job: daily, jobs: jobs, titles: titles, open: automation.Open{Edit: true}, draft: draft{job: daily.ID, values: map[string]string{fieldName: "a 2"}, err: "give the job a name"}},
	}
}
