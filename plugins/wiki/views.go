package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/wikiroot"
)

const (
	viewPrefix   = "wiki.view/"
	pageGoneText = "This page is gone."
)

func viewSlot(local string) string {
	return viewPrefix + local
}

func viewPage(slot string) (string, bool) {
	id, ok := strings.CutPrefix(slot, viewPrefix+pageLocal)
	return id, ok && id != ""
}

func pagesOf(ids []string) []string {
	var out []string
	for _, local := range contract.LocalIDs(ids, sectionID) {
		if id, ok := strings.CutPrefix(local, pageLocal); ok && id != "" {
			out = append(out, id)
		}
	}
	return out
}

func (w *wiki) setViews(workspaceID string, screen contract.UIScreen) bool {
	front, behind := pagesOf(screen.Views), pagesOf(screen.ViewsBehind)
	u := w.workspace(workspaceID)
	w.mu.Lock()
	defer w.mu.Unlock()
	if slices.Equal(u.views, front) && slices.Equal(u.behind, behind) {
		return false
	}
	u.views, u.behind = front, behind
	return true
}

func (w *wiki) screenEvent(ctx context.Context, payload json.RawMessage) {
	var screen contract.UIScreen
	if err := json.Unmarshal(payload, &screen); err != nil || screen.Workspace == "" {
		return
	}
	if w.setViews(screen.Workspace, screen) {
		logError("render "+screen.Workspace, w.renderNow(ctx, screen.Workspace))
	}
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
	w.mu.Lock()
	front, behind := slices.Clone(u.views), slices.Clone(u.behind)
	w.mu.Unlock()
	keep := map[string]bool{}
	for _, id := range append(slices.Clone(front), behind...) {
		keep[viewSlot(pageLocal+id)] = true
	}
	for _, id := range front {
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
		if err := w.push(ctx, u, f.ws.ID, viewSlot(pageLocal+id), node); err != nil {
			return err
		}
	}
	w.dropViews(ctx, u, f.ws.ID, keep)
	return nil
}

func (w *wiki) dropViews(ctx context.Context, u *workspaceUI, workspaceID string, keep map[string]bool) {
	w.mu.Lock()
	var gone []string
	for slot := range u.sent {
		if strings.HasPrefix(slot, viewPrefix) && !keep[slot] {
			gone = append(gone, slot)
			delete(u.sent, slot)
		}
	}
	w.mu.Unlock()
	slices.Sort(gone)
	for _, slot := range gone {
		logError("drop view", w.h.DropSlot(ctx, workspaceID, slot))
	}
}
