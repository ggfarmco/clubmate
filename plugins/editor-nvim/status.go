package main

import (
	"context"
	"path/filepath"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
)

const (
	openErrorEvent = "open_error"
	docOpenEvent   = "docOpen"
	openErrorMax   = 80
)

func (a *app) nvimEvent(h *pluginsdk.Host, e *editor, ev nvimEvent) {
	ctx := h.Own("follow the editor")
	if ev.Event == openErrorEvent {
		e.X.setOpenError(shortError(ev.Message))
		a.scheduleStatus(h, e)
		return
	}
	if ev.Event == importEvent {
		go a.importFromEditor(h, e)
		return
	}
	if ev.Event == docOpenEvent {
		go a.openDoc(h, e, ev.File)
		return
	}
	branch, refresh := "", ev.Event == "BufEnter" || ev.Event == "DirChanged"
	if refresh {
		branch = gitrepo.BranchAt(ctx, branchDir(ev.File, e.Root))
	}
	e.X.update(ev, branch, refresh)
	a.scheduleStatus(h, e)
}

func (a *app) refreshStatus(h *pluginsdk.Host, workspaceID string) {
	for _, e := range a.host.Workspace(workspaceID) {
		a.scheduleStatus(h, e)
	}
}

func (a *app) openDoc(h *pluginsdk.Host, e *editor, path string) {
	if err := h.RunCommand(h.Own("open a document from the editor"), cmdid.DocsOpen, e.ID, map[string]string{"path": path}, nil); err != nil {
		e.X.setOpenError(shortError(err.Error()))
		a.scheduleStatus(h, e)
	}
}

func (a *app) fsChanged(_ context.Context, h *pluginsdk.Host, ev pluginsdk.FSChange) {
	if a.heads.Moved(ev) {
		go a.refreshBranches(h, ev.WorkspaceID)
	}
}

func (a *app) watch(ctx context.Context, h *pluginsdk.Host, p pluginsdk.Workspace) {
	if err := a.heads.Watch(ctx, h, p); err != nil {
		logError("watch "+p.ID, err)
	}
}

func (a *app) unwatch(ctx context.Context, h *pluginsdk.Host, workspaceID string) {
	if err := a.heads.Unwatch(ctx, h, workspaceID); err != nil {
		logError("unwatch "+workspaceID, err)
	}
}

func (a *app) refreshBranches(h *pluginsdk.Host, workspaceID string) {
	ctx := h.Own("read the branches of the editors")
	a.branchMu.Lock()
	defer a.branchMu.Unlock()
	for _, e := range a.host.Workspace(workspaceID) {
		if connected(e) == nil {
			continue
		}
		file := e.X.current().File
		if e.X.setBranch(file, gitrepo.BranchAt(ctx, branchDir(file, e.Root))) {
			a.scheduleStatus(h, e)
		}
	}
}

func shortError(msg string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(msg), "\n")
	runes := []rune(first)
	if len(runes) > openErrorMax {
		return string(runes[:openErrorMax]) + "..."
	}
	return first
}

func branchDir(file, root string) string {
	if file != "" {
		return filepath.Dir(file)
	}
	return root
}
