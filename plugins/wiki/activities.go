package main

import (
	"cmp"
	"context"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/wikiapi"
)

const (
	pageLocal = wikiapi.PageLocal
	pageGlyph = "doc.text"
	pageWord  = "page"
)

func pageActivityID(id string) string {
	return contract.ActivityID(sectionID, pageLocal+id)
}

func (w *wiki) refreshActivities(ctx context.Context, workspaceID string) error {
	ws, err := w.h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	var all []recentRow
	for _, p := range w.projects(ctx, ws) {
		pages, err := Open(p, w.now).List(ctx, true)
		if err != nil {
			logError("list "+p.Dir, err)
			continue
		}
		for _, pg := range pages {
			all = append(all, recentRow{Project: p.Name, Page: pg})
		}
	}
	w.publishActivities(ctx, workspaceID, all)
	return nil
}

func (w *wiki) publishActivities(ctx context.Context, workspaceID string, rows []recentRow) {
	list := make([]contract.Activity, 0, len(rows))
	for _, r := range rows {
		if r.Page.Shadow {
			continue
		}
		list = append(list, contract.Activity{
			ID: pageActivityID(pageID(r.Project, r.Page.Path)), Kind: contract.ActivityPage, Title: cmp.Or(r.Page.Title, r.Page.Path),
			Glyph: pageGlyph, State: contract.StateDone, Word: pageWord,
		})
	}
	logError("publish activities", pluginsdk.PublishActivities(ctx, w.h, workspaceID, sectionID, list))
}
