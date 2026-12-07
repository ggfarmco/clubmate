package main

import (
	"context"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

const (
	sectionID = "cron"
	jobLocal  = "job/"
	jobGlyph  = "clock"
	jobWord   = "job"
)

func jobActivityID(plugin, id string) string {
	return contract.ActivityID(plugin, jobLocal+id)
}

func (a *app) publishActivities(ctx context.Context, workspace string) {
	jobs := a.registry.InWorkspace(workspace)
	list := make([]contract.Activity, 0, len(jobs))
	for _, j := range jobs {
		list = append(list, contract.Activity{
			ID: jobActivityID(sectionID, j.ID), Kind: contract.ActivityPage, Title: j.Name, Glyph: jobGlyph,
			State: contract.StateDone, Word: jobWord,
		})
	}
	logError(pluginsdk.PublishActivities(ctx, a.host, workspace, sectionID, list))
}
