package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/asking"
)

const viewPrefix = "agents.view/"

func viewSlot(local string) string {
	return viewPrefix + local
}

func sessionViewSlot(sid string) string {
	return viewSlot(sessionLocal + sid)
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

type renderedView struct {
	screen *screen
	node   sdui.Node
}

func (v *renderedView) screenOf() *screen {
	if v == nil {
		return nil
	}
	return v.screen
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
	if id == decidePage {
		flow := asking.FlowID{Workspace: workspaceID, Client: flowMac}
		if !a.flows.Pass(flow).Open {
			return ""
		}
		_, st, _ := a.flowNow(flow)
		return st.treeRow()
	}
	if sid, ok := strings.CutPrefix(cmp.Or(id, selected), timesPrefix); ok && a.session(sid) != nil {
		return sid
	}
	if id == "" || queue || !pageID(id) && a.session(askOwner(id)) == nil {
		return selected
	}
	return id
}

func (a *app) focusSlot(workspaceID, sid string) (string, bool) {
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	selected := p.selected
	a.uiMu.Unlock()
	if askPageID(selected) && askOwner(selected) == askOwner(sid) {
		return pageViewSlot(selected), true
	}
	return sessionViewSlot(askOwner(sid)), false
}

func (a *app) renderView(ctx context.Context, p *workspaceUI, workspace pluginsdk.Workspace, f *listFrame, slot string, rendered map[string]*renderedView, onScreen map[string]bool) error {
	kind, id, _ := parseViewSlot(slot)
	node := sdui.Empty("")
	switch {
	case kind == contract.ActivitySession:
		if s := a.session(id); s != nil && s.snapshot().Workspace == workspace.ID {
			a.settleOnDraw(p, s, f.children[id])
			sc := a.sessionScreen(ctx, workspace, f, s)
			sc.Back = a.reviewCrumb(ctx, workspace.ID, sc.View.Session, sc.GateReview)
			sc.Chips = a.viewChips(ctx, workspace.ID, sc.View.Session)
			node = mainView(sc)
			rendered[id] = &renderedView{screen: &sc, node: node}
			onScreen[id] = true
		}
	case id == openPage:
		q := a.openQueueScreen(workspace.ID, f.rows, a.queueCurrent(workspace.ID, f.selected))
		q.Now = time.Now()
		node = openQueueView(q)
	case id == decidePage:
		page, ok := a.flowPage(ctx, workspace, flowMac)
		if !ok {
			return nil
		}
		node = page
	case timesPageOf(id):
		node = a.timesNode(workspace, timesPlace{page: id})
	default:
		node = a.pageView(ctx, workspace.ID, id, "", f.infos, chatBar)
	}
	return a.push(ctx, p, workspace.ID, slot, node)
}

func (a *app) renderNewViews(ctx context.Context, workspaceID string, p *workspaceUI) error {
	slots := a.shownSlots(workspaceID)
	p.render.Lock()
	defer p.render.Unlock()
	f := p.frame
	if f == nil {
		return nil
	}
	var workspace pluginsdk.Workspace
	for _, slot := range slots {
		if kind, _, ok := parseViewSlot(slot); !ok || kind != contract.ActivitySession {
			continue
		}
		if _, sent := p.sent[slot]; sent {
			continue
		}
		if workspace.ID == "" {
			var err error
			if workspace, err = a.host.GetWorkspace(ctx, workspaceID); err != nil {
				return err
			}
		}
		if err := a.renderView(ctx, p, workspace, f, slot, map[string]*renderedView{}, map[string]bool{}); err != nil {
			return err
		}
	}
	return nil
}

const pushedViewGrace = 30 * time.Second

func (a *app) renderSessionView(ctx context.Context, workspaceID, sid string) error {
	p := a.workspaceState(workspaceID)
	p.render.Lock()
	defer p.render.Unlock()
	ctx, cancel := context.WithTimeout(ctx, a.renderBudget())
	defer cancel()
	workspace, err := a.host.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	menus := menuSourcesOf(a.refs(workspaceID), a.rowTools(workspace), a.spaceFolders(ctx, workspace))
	f := &listFrame{children: map[string]string{}, menus: menus}
	slot := sessionViewSlot(sid)
	if p.pushed == nil {
		p.pushed = map[string]time.Time{}
	}
	p.pushed[slot] = time.Now()
	return a.renderView(ctx, p, workspace, f, slot, map[string]*renderedView{}, map[string]bool{})
}

func (a *app) foldLeft(ctx context.Context, p *workspaceUI, workspace pluginsdk.Workspace, f *listFrame, ui contract.UIScreen) {
	if !screenKnown(ui) {
		return
	}
	open := openSessions(ui)
	var left []string
	for slot := range p.sent {
		if kind, id, ok := parseViewSlot(slot); ok && kind == contract.ActivitySession && !slices.Contains(open, id) {
			left = append(left, id)
		}
	}
	slices.Sort(left)
	for _, id := range left {
		s := a.session(id)
		if s == nil || s.snapshot().Workspace != workspace.ID || !s.settleFold(f.children[id], true) {
			continue
		}
		go s.changed(changeUpdate, true)
		if !s.resultState(f.children[id]).Folded {
			continue
		}
		slot := sessionViewSlot(id)
		if err := a.renderView(ctx, p, workspace, f, slot, map[string]*renderedView{}, map[string]bool{}); err != nil {
			logError("draw the result of a session the user left", err)
			continue
		}
		if p.pushed == nil {
			p.pushed = map[string]time.Time{}
		}
		p.pushed[slot] = time.Now()
	}
}

func (a *app) dropViews(ctx context.Context, p *workspaceUI, workspaceID string, ui contract.UIScreen) {
	keep := map[string]bool{}
	for _, local := range append(ui.ViewLocals(sectionID), ui.ViewLocalsBehind(sectionID)...) {
		keep[viewSlot(local)] = true
	}
	for slot, at := range p.pushed {
		if keep[slot] || time.Since(at) > pushedViewGrace {
			delete(p.pushed, slot)
			continue
		}
		keep[slot] = true
	}
	var gone []string
	for slot := range p.sent {
		if strings.HasPrefix(slot, viewPrefix) && !keep[slot] {
			gone = append(gone, slot)
		}
	}
	slices.Sort(gone)
	for _, slot := range gone {
		delete(p.sent, slot)
		if err := a.host.DropSlot(ctx, workspaceID, slot); err != nil {
			fmt.Fprintln(os.Stderr, "agents: drop view:", err)
		}
	}
}

func viewChatContext(ui contract.UIScreen, worktree string) (chatContext, bool) {
	if worktree == "" {
		return chatContext{}, false
	}
	for _, root := range ui.ViewLocals(editorSection) {
		if sameTree(root, worktree) {
			return chatContext{Slot: codeSlot, Key: codeChatPrefix + root, Root: root, Scratch: true}, true
		}
	}
	return chatContext{}, false
}

func (a *app) viewChips(ctx context.Context, workspaceID string, rec record) []contextChip {
	cc, ok := viewChatContext(a.shownScreen(workspaceID), rec.Worktree)
	if !ok {
		return nil
	}
	return a.shownChips(workspaceID, cc, rec, a.branchOf(ctx, rec))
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
	if err := a.saved().Set(previousKey+workspaceID, from); err != nil {
		fmt.Fprintln(os.Stderr, "agents: store the previous session:", err)
	}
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
