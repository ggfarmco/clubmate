package main

import (
	"context"
	"strconv"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

const (
	taskLocal = "task/"
	listLocal = "list/"
	taskWord  = "task"
	listWord  = "page"
	listGlyph = "list.bullet"
)

var activityStatuses = []string{statusInProgress, statusTodo, statusIdea, statusNotNow, statusDone, statusWontDo}

func taskActivityID(id int) string {
	return contract.ActivityID(sectionID, taskLocal+strconv.Itoa(id))
}

func listActivityID(status string) string {
	return contract.ActivityID(sectionID, listLocal+status)
}

// taskActivities starts with the lists and goes on by status, since a long backlog keeps only the start of what it publishes.
func taskActivities(tasks []Task) []contract.Activity {
	out := make([]contract.Activity, 0, len(tasks)+len(activityStatuses))
	for _, s := range activityStatuses {
		out = append(out, contract.Activity{
			ID: listActivityID(s), Kind: contract.ActivityPage, Title: statusLabels[s], Glyph: listGlyph,
			State: contract.StateDone, Word: listWord,
		})
	}
	for _, s := range activityStatuses {
		for _, t := range tasks {
			if t.Status != s || closed(s) {
				continue
			}
			out = append(out, contract.Activity{
				ID: taskActivityID(t.ID), Kind: contract.ActivityPage, Title: t.Title, Glyph: statusIcons[s],
				State: contract.StateDone, Word: taskWord,
			})
		}
	}
	return out
}

func (b *backlog) publishActivities(ctx context.Context, workspaceID string, tasks []Task) {
	logError("publish activities", pluginsdk.PublishActivities(ctx, b.h, workspaceID, sectionID, taskActivities(tasks)))
}
