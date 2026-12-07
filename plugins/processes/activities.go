package main

import (
	"cmp"
	"context"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

const (
	groupLocal   = "group/"
	allTitle     = "All processes"
	allGlyph     = "cpu"
	processWord  = "processes"
	defaultGlyph = "gearshape"
)

func processActivities(plugin string, groups []group) []contract.Activity {
	out := make([]contract.Activity, 0, len(groups)+1)
	out = append(out, contract.Activity{ID: contract.ActivityID(plugin, allID), Kind: contract.ActivityPage, Title: allTitle, Glyph: allGlyph, State: contract.StateDone, Word: processWord})
	for _, g := range groups {
		out = append(out, contract.Activity{
			ID: contract.ActivityID(plugin, groupLocal+g.ID), Kind: contract.ActivityPage, Title: g.Title,
			Glyph: cmp.Or(ownerIcons[g.Owner], defaultGlyph), State: contract.StateDone, Word: processWord,
		})
	}
	return out
}

func (a *app) publishActivities(ctx context.Context, h *pluginsdk.Host, workspaceID string, groups []group) {
	logError("publish activities", pluginsdk.PublishActivities(ctx, h, workspaceID, h.PluginID(), processActivities(h.PluginID(), groups)))
}
