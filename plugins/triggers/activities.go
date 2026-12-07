package main

import (
	"context"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

const (
	sectionID    = "triggers"
	triggerLocal = "trigger/"
	triggerGlyph = "bolt"
	triggerWord  = "trigger"
)

func triggerActivityID(plugin, id string) string {
	return contract.ActivityID(plugin, triggerLocal+id)
}

func (a *app) publishActivities(ctx context.Context, workspace string, triggers []*Trigger) {
	list := make([]contract.Activity, 0, len(triggers))
	for _, t := range triggers {
		list = append(list, contract.Activity{
			ID: triggerActivityID(sectionID, t.ID), Kind: contract.ActivityPage, Title: t.Name, Glyph: triggerGlyph,
			State: contract.StateDone, Word: triggerWord,
		})
	}
	logError(pluginsdk.PublishActivities(ctx, a.host, workspace, sectionID, list))
}
