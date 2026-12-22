package main

import (
	"context"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/slots"
	"clubmate/plugins/internal/wikiroot"
)

const (
	viewPrefix   = "wiki.view/" + pageLocal
	pageGoneText = "This page is gone."
)

func viewPage(slot string) (string, bool) {
	id, ok := strings.CutPrefix(slot, viewPrefix)
	return id, ok && id != ""
}

func pagesOf(activities []string) []string {
	return slots.LocalViews(activities, sectionID, pageLocal)
}

type viewsFrame struct {
	ws       contract.Workspace
	projects []wikiroot.Project
	stores   map[string]*Store
	all      []recentRow
	listed   []projectView
	selected string
	history  bool
	change   string
	collapse map[string]bool
	find     find
}

func (w *wiki) renderViews(ctx context.Context, u *workspaceUI, f viewsFrame) error {
	views := w.painter.Views(f.ws.ID)
	for _, id := range views.Front {
		node := sdui.Empty(pageGoneText)
		if row, ok := findRow(f.all, id); ok {
			current := id == f.selected
			history, query := current && f.history, find{}
			if current {
				query = f.find
			}
			m := w.pageData(ctx, f.ws, f.projects, f.stores[row.Project], row, projectPages(f.listed, row.Project), history, query)
			if history {
				w.historyData(ctx, f.stores[row.Project], &m, f.change, f.collapse)
			}
			w.markOpened(ctx, f.ws.ID, u, row, f.all)
			node = mainView(m)
		}
		if err := w.painter.Push(ctx, w.h, f.ws.ID, w.painter.Slot(id), node); err != nil {
			return err
		}
	}
	logError("drop view", w.painter.DropGoneViews(ctx, w.h, f.ws.ID, views))
	return nil
}
