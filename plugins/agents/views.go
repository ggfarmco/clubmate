package main

import (
	"cmp"
	"strings"

	"clubmate/pkg/contract"
)

const viewPrefix = "agents.view/"

func viewSlot(local string) string {
	return viewPrefix + local
}

func pageViewSlot(id string) string {
	return viewSlot(pageLocal + id)
}

func parseViewSlot(slot string) (kind, id string, ok bool) {
	local, ok := strings.CutPrefix(slot, viewPrefix)
	if !ok {
		return "", "", false
	}
	if id, ok := strings.CutPrefix(local, sessionLocal); ok && id != "" {
		return contract.ActivitySession, id, true
	}
	if id, ok := strings.CutPrefix(local, pageLocal); ok && id != "" {
		return contract.ActivityPage, id, true
	}
	return "", "", false
}

func keysSubject(ui contract.UIScreen) (string, bool) {
	local := ui.KeysLocal(sectionID)
	if id, ok := strings.CutPrefix(local, sessionLocal); ok {
		return id, false
	}
	if id, ok := strings.CutPrefix(local, pageLocal); ok {
		return id, id == openPage
	}
	return "", false
}

func (a *app) treeSelection(workspaceID, selected string) string {
	id, queue := keysSubject(a.shownScreen(workspaceID))
	if sid, ok := strings.CutPrefix(cmp.Or(id, selected), timesPrefix); ok && a.session(sid) != nil {
		return sid
	}
	if id == "" || queue || !pageID(id) && a.session(askOwner(id)) == nil {
		return selected
	}
	return id
}

func keysTarget(ui contract.UIScreen) string {
	id, queue := keysSubject(ui)
	if queue {
		return ""
	}
	return id
}

func (a *app) rememberKeys(workspaceID, from string) {
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	p.previous, p.prevSet = from, true
	a.uiMu.Unlock()
}

func (u *uiState) keysSession(workspaceID string) string {
	local := u.shownScreen(workspaceID).KeysLocal(sectionID)
	id, _ := strings.CutPrefix(local, sessionLocal)
	if id == local {
		return ""
	}
	return id
}

func (u *uiState) keysRun(workspaceID string) string {
	id, _ := strings.CutPrefix(u.shownScreen(workspaceID).KeysLocal(sectionID), pageLocal)
	if !strings.HasPrefix(id, runPrefix) {
		return ""
	}
	return runPrefix + runOf(id)
}
