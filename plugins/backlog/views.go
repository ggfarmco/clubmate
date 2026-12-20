package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const viewPrefix = "backlog.view/"

func viewSlot(local string) string {
	return viewPrefix + local
}

func viewsOf(ids []string) []string {
	var out []string
	for _, local := range contract.LocalIDs(ids, sectionID) {
		if strings.HasPrefix(local, taskLocal) || strings.HasPrefix(local, listLocal) {
			out = append(out, local)
		}
	}
	return out
}

func (b *backlog) setViews(workspaceID string, screen contract.UIScreen) bool {
	front, behind := viewsOf(screen.Views), viewsOf(screen.ViewsBehind)
	w := b.workspace(workspaceID)
	b.mu.Lock()
	defer b.mu.Unlock()
	if slices.Equal(w.views, front) && slices.Equal(w.behind, behind) {
		return false
	}
	w.views, w.behind = front, behind
	return true
}

func (b *backlog) screenEvent(ctx context.Context, payload json.RawMessage) {
	var screen contract.UIScreen
	if err := json.Unmarshal(payload, &screen); err != nil || screen.Workspace == "" {
		return
	}
	if b.setViews(screen.Workspace, screen) {
		b.render(ctx, screen.Workspace)
	}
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

func (b *backlog) renderViews(ctx context.Context, w *workspaceUI, workspaceID string, tasks []Task, byID map[int]Task, detailOf func(*Task, int, int) detail, pages map[string]int, rev int) error {
	b.mu.Lock()
	front, behind := slices.Clone(w.views), slices.Clone(w.behind)
	b.mu.Unlock()
	keep := map[string]bool{}
	for _, local := range append(slices.Clone(front), behind...) {
		keep[viewSlot(local)] = true
	}
	var errs []error
	for _, local := range front {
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
			node = sidebarView(inStatus, "", map[string]bool{}, pages, rev, "", "", false)
		}
		if err := b.push(ctx, w, workspaceID, viewSlot(local), node); err != nil {
			errs = append(errs, err)
		}
	}
	b.dropViews(ctx, w, workspaceID, keep)
	return errors.Join(errs...)
}

func (b *backlog) dropViews(ctx context.Context, w *workspaceUI, workspaceID string, keep map[string]bool) {
	b.mu.Lock()
	var gone []string
	for slot := range w.sent {
		if strings.HasPrefix(slot, viewPrefix) && !keep[slot] {
			gone = append(gone, slot)
			delete(w.sent, slot)
		}
	}
	b.mu.Unlock()
	slices.Sort(gone)
	for _, slot := range gone {
		logError("drop view", b.h.DropSlot(ctx, workspaceID, slot))
	}
}

const (
	boardNode    = "sendBoard"
	boardsWait   = 2 * time.Second
	sendWait     = 10 * time.Second
	boardKey     = "f"
	boardPrompt  = "Send to a board…"
	boardCaption = "Board"
)

type boardRow struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

func (b *backlog) factoryBoards(ctx context.Context, workspaceID string) []boardRow {
	ctx, cancel := context.WithTimeout(ctx, boardsWait)
	defer cancel()
	var rows []boardRow
	if err := b.h.RunCommand(ctx, cmdid.FactoryBoards, workspaceID, struct{}{}, &rows); err != nil {
		return nil
	}
	return rows
}

func (b *backlog) sendToBoard(ctx context.Context, workspaceID string, w *workspaceUI, task int, board string) error {
	if task == 0 || board == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, sendWait)
	defer cancel()
	err := b.h.RunCommand(ctx, cmdid.FactoryCardFromBacklog, workspaceID, map[string]any{"task": task, "board": board}, nil)
	b.mu.Lock()
	defer b.mu.Unlock()
	w.fieldRev++
	if err != nil {
		w.fieldError = fieldError{task: task, field: boardNode, text: caption(err)}
		return nil
	}
	if w.fieldError.field == boardNode {
		w.fieldError = fieldError{}
	}
	return nil
}

func boardPicker(t *Task, d detail) (sdui.Node, bool) {
	if len(d.boards) == 0 || closed(t.Status) {
		return sdui.Node{}, false
	}
	opts := make([]sdui.Option, 0, len(d.boards)+1)
	opts = append(opts, sdui.Option{Value: "", Label: boardPrompt})
	for _, row := range d.boards {
		opts = append(opts, sdui.Option{Value: row.ID, Label: row.Title})
	}
	picker := sdui.WithShortcut(sdui.Select(boardNode, opts, ""), boardKey)
	if err := d.errs[boardNode]; err != "" {
		picker = sdui.WithError(picker, err)
	}
	return sdui.HStack(sdui.MutedText(boardCaption), picker), true
}
