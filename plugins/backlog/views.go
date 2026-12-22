package main

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const viewPrefix = "backlog.view/"

func viewsOf(ids []string) []string {
	var out []string
	for _, local := range contract.LocalIDs(ids, sectionID) {
		if strings.HasPrefix(local, taskLocal) || strings.HasPrefix(local, listLocal) {
			out = append(out, local)
		}
	}
	return out
}

func (b *backlog) fromView(w *workspaceUI, ev pluginsdk.UIEvent) pluginsdk.UIEvent {
	local, ok := strings.CutPrefix(ev.Slot, viewPrefix)
	if !ok {
		return ev
	}
	if n, ok := strings.CutPrefix(local, taskLocal); ok {
		if id, err := strconv.Atoi(n); err == nil {
			b.mu.Lock()
			w.selectTask(id)
			b.mu.Unlock()
			ev.Slot = mainSlot
		}
		return ev
	}
	if strings.HasPrefix(local, listLocal) {
		ev.Slot = sidebarSlot
	}
	return ev
}

func (b *backlog) renderViews(ctx context.Context, w *workspaceUI, workspaceID string, tasks []Task, byID map[int]Task, detailOf func(*Task, int, int) detail, rows rowInfo, pages map[string]int, rev int) error {
	views := b.painter.Views(workspaceID)
	var errs []error
	for _, local := range views.Front {
		var node sdui.Node
		if n, ok := strings.CutPrefix(local, taskLocal); ok {
			id, _ := strconv.Atoi(n)
			var task *Task
			if t, ok := byID[id]; ok {
				task = &t
			}
			noteVer := 0
			if task != nil {
				noteVer = b.noteShown(w, task.ID, task.Note)
			}
			node = mainView(task, detailOf(task, id, noteVer))
		} else {
			status := strings.TrimPrefix(local, listLocal)
			inStatus := slices.DeleteFunc(slices.Clone(tasks), func(t Task) bool { return t.Status != status })
			node = sidebarView(inStatus, rows, "", map[string]bool{}, pages, rev, "", "", false)
		}
		if err := b.painter.Push(ctx, b.h, workspaceID, b.painter.Slot(local), node); err != nil {
			errs = append(errs, err)
		}
	}
	logError("drop view", b.painter.DropGoneViews(ctx, b.h, workspaceID, views))
	return errors.Join(errs...)
}
