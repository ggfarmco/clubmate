package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/agent/npm"
	"clubmate/plugins/agents/internal/claudectx"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/gitrepo"
)

const (
	sidebarSlot    = "agents.sidebar"
	mainSlot       = "agents.main"
	splitSlot      = "agents.split"
	successorTopic = "agents.successor"
	splitHideNode  = "splitHide"
	splitHideLabel = "Hide split"
	sectionID      = "agents"
	codeSlot       = "editor-nvim.chat"
	editorSection  = "editor-nvim"
	wikiChatSlot   = "wiki.chat"
	wikiSection    = "wiki"

	renderEvery    = 100 * time.Millisecond
	listEvery      = time.Second
	tickEvery      = 30 * time.Second
	maxSidebarRows = 1000
	renderTimeout  = 10 * time.Second

	selectedKey  = "selected/"
	collapsedKey = "collapsed/"
	codeKey      = "code/"
)

type uiState struct {
	uiMu           sync.Mutex
	clock          clock
	ui             map[string]*workspaceUI
	goneWorkspaces map[string]bool
	reposChecked   map[string]bool
	auth           map[string]authCommand
	signIns        map[string]string
	browserAuth    map[string]context.CancelFunc
	nodeProblem    string
	installing     map[string]bool
	signInFailed   map[string]string
	resumable      map[string]bool
	forks          map[string]bool
	steers         map[string]bool
	noResume       map[string]bool
	advisors       map[string]string
	defaults       defaultCache
	present        map[string]bool
	sections       map[string]string
	watched        map[string][]string
	screens        map[string]contract.UIScreen
	editorFiles    map[string]editorFile
	currentReviews map[string]map[string]string
	wikiPages      map[string]wikiPage
}

const editorFileTopic = "editor-nvim.file"

type editorFile struct {
	Workspace string `json:"workspace"`
	Root      string `json:"root"`
	Path      string `json:"path"`
}

type workspaceUI struct {
	render      sync.Mutex
	sent        map[string][]byte
	throttle    *throttle
	tick        *ticker
	settle      *ticker
	listDue     atomic.Bool
	frame       *listFrame
	onScreen    map[string]bool
	selected    string
	queue       bool
	query       string
	closed      int
	older       int
	restored    bool
	collapsed   map[string]bool
	folds       bool
	picker      pickerState
	sessions    map[string]*sessionUI
	focusAfter  string
	chat        map[string]chatEntry
	chatRead    bool
	folder      *folderSheet
	archive     *archiveSheet
	cleanup     *cleanupSheet
	repos       *reposSheet
	gate        string
	gatePick    string
	gateSheet   *gateDraft
	dock        string
	inboxMore   map[string]bool
	inboxLoaded bool
	back        string
	previous    string
	prevSet     bool
	askLeftMu   sync.Mutex
	askLeft     map[string]string
	askLeftSet  bool
	reviewFrom  reviewTrail
	beside      map[string]string
	focusNode   asideFocus
	askFocus    askFocusAt
}

type sessionUI struct {
	window       transcriptWindow
	expanded     map[string]bool
	attachments  []pendingAttachment
	nextID       int
	gen          int
	signIn       string
	anchor       string
	anchorTurn   int
	anchorRev    int
	open         openDraft
	openPrefills map[string]elicitPrefill
	repos        reposChoice
	restoreNote  string
	sendBack     *sendBackDraft
	reviewBase   string

	context         bool
	contextSelected string
	contextOpen     map[string]bool
	contextReader   *claudectx.Reader
	contextOff      map[string]string

	tourHidden bool
}

func newUIState() uiState {
	return uiState{
		ui: map[string]*workspaceUI{}, goneWorkspaces: map[string]bool{}, reposChecked: map[string]bool{}, auth: map[string]authCommand{}, signIns: map[string]string{}, browserAuth: map[string]context.CancelFunc{}, installing: map[string]bool{}, signInFailed: map[string]string{},
		resumable: map[string]bool{}, forks: map[string]bool{}, steers: map[string]bool{}, noResume: map[string]bool{}, advisors: map[string]string{},
		present: map[string]bool{}, sections: map[string]string{}, watched: map[string][]string{}, screens: map[string]contract.UIScreen{}, editorFiles: map[string]editorFile{},
		currentReviews: map[string]map[string]string{}, wikiPages: map[string]wikiPage{},
	}
}

func (a *app) workspaceState(workspaceID string) *workspaceUI {
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	p, ok := a.ui[workspaceID]
	if !ok {
		p = &workspaceUI{sent: map[string][]byte{}, collapsed: map[string]bool{}, sessions: map[string]*sessionUI{}}
		c := cmp.Or[clock](a.clock, realClock{})
		p.throttle = newThrottle(c, renderEvery, func() { a.renderDue(workspaceID, p) })
		p.tick = newTicker(c, tickEvery, p.kick)
		p.settle = newTicker(c, listEvery, p.kick)
		a.ui[workspaceID] = p
	}
	return p
}

func (a *app) sessionState(workspaceID, sid string) *sessionUI {
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	v, ok := p.sessions[sid]
	if !ok {
		v = &sessionUI{expanded: map[string]bool{}}
		p.sessions[sid] = v
	}
	return v
}

func (p *workspaceUI) kick() {
	p.listDue.Store(true)
	p.throttle.kick()
}

func (p *workspaceUI) kickStream() {
	p.settle.arm()
	p.throttle.kick()
}

func (a *app) kick(workspaceID string) {
	if !a.goneWorkspace(workspaceID) {
		a.workspaceState(workspaceID).kick()
	}
}

func (a *app) kickStream(workspaceID, sid string) {
	if a.goneWorkspace(workspaceID) {
		return
	}
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	hidden := p.onScreen != nil && !p.onScreen[sid] && sid != p.selected
	a.uiMu.Unlock()
	if hidden {
		p.settle.arm()
		return
	}
	p.kickStream()
}

func (a *app) goneWorkspace(workspaceID string) bool {
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	return a.goneWorkspaces[workspaceID]
}

func (a *app) forgetWorkspace(workspaceID string) {
	a.uiMu.Lock()
	a.goneWorkspaces[workspaceID] = true
	p := a.ui[workspaceID]
	delete(a.ui, workspaceID)
	delete(a.present, workspaceID)
	delete(a.sections, workspaceID)
	delete(a.watched, workspaceID)
	delete(a.screens, workspaceID)
	delete(a.editorFiles, workspaceID)
	delete(a.currentReviews, workspaceID)
	delete(a.wikiPages, workspaceID)
	a.uiMu.Unlock()
	a.reminders.mu.Lock()
	delete(a.reminders.byWS, workspaceID)
	a.reminders.mu.Unlock()
	a.runNeeds.mu.Lock()
	delete(a.runNeeds.byWS, workspaceID)
	a.runNeeds.mu.Unlock()
	if p != nil {
		p.throttle.stop()
		p.tick.stop()
		p.settle.stop()
	}
}

func (a *app) forgetSession(ctx context.Context, workspaceID, sid string) {
	a.cancelSignIn(ctx, workspaceID, sid)
	a.uiMu.Lock()
	if p := a.ui[workspaceID]; p != nil {
		delete(p.sessions, sid)
	}
	delete(a.noResume, sid)
	a.uiMu.Unlock()
}

func (a *app) renderAll(ctx context.Context) {
	workspaces, err := a.host.ListWorkspaces(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: list workspaces:", err)
		return
	}
	a.removeLeftoverTerminals(ctx, workspaces)
	for _, p := range workspaces {
		if err := a.renderSlots(ctx, p.ID, a.slots()); err != nil {
			fmt.Fprintln(os.Stderr, "agents: render:", err)
		}
	}
}

func (a *app) renderLogged(workspaceID string) {
	ctx, cancel := context.WithTimeout(context.Background(), renderTimeout)
	defer cancel()
	if err := a.render(ctx, workspaceID); err != nil {
		fmt.Fprintln(os.Stderr, "agents: render:", err)
	}
}

func (a *app) render(ctx context.Context, workspaceID string) error {
	a.sweepOffers(ctx, workspaceID, false)
	return a.renderSlots(ctx, workspaceID, a.shownSlots(workspaceID))
}

type listFrame struct {
	selected string
	queue    bool
	all      []record
	children map[string]string
	rows     []sessionRow
	infos    []sessionInfo
}

func (a *app) renderDue(workspaceID string, p *workspaceUI) {
	if p.listDue.Swap(false) {
		a.renderLogged(workspaceID)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), renderTimeout)
	defer cancel()
	if err := a.renderStream(ctx, workspaceID, p); err != nil {
		fmt.Fprintln(os.Stderr, "agents: render:", err)
	}
}

func (a *app) renderStream(ctx context.Context, workspaceID string, p *workspaceUI) error {
	slots := a.shownSlots(workspaceID)
	if len(slots) == 0 {
		return nil
	}
	p.render.Lock()
	defer p.render.Unlock()
	a.uiMu.Lock()
	selected, queue := p.selected, p.queue
	a.uiMu.Unlock()
	f := p.frame
	if f == nil || f.selected != selected || f.queue != queue {
		return a.renderList(ctx, p, workspaceID, slots)
	}
	workspace, err := a.host.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	return a.renderPanes(ctx, p, workspace, slots, f)
}

func (a *app) renderSlots(ctx context.Context, workspaceID string, slots []string) error {
	if len(slots) == 0 {
		return nil
	}
	p := a.workspaceState(workspaceID)
	p.render.Lock()
	defer p.render.Unlock()
	return a.renderList(ctx, p, workspaceID, slots)
}

func (a *app) renderList(ctx context.Context, p *workspaceUI, workspaceID string, slots []string) error {
	p.frame = nil
	workspace, err := a.host.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	home, _, _ := workRoot(workspace)
	all := a.list(workspaceID)
	kids := kidsOf(all)
	groups := groupKeys(all, home)
	infos := a.infosOf(workspaceID, all)
	runs := a.graphs.Runs(workspaceID)
	a.setOlderIn(infos, workspaceID, runs)
	older := map[string]bool{}
	children := map[string]string{}
	for i := range infos {
		if infos[i].Older {
			older[infos[i].ID] = true
		}
		if infos[i].ChildStatus != "" {
			children[infos[i].ID] = infos[i].ChildStatus
		}
	}
	recs := sidebarWindow(all, older)
	selected, err := a.resolveSelected(ctx, workspaceID, recs)
	if err != nil {
		return err
	}
	a.uiMu.Lock()
	olderExtra := p.older
	a.uiMu.Unlock()
	side, show := olderSidebar(olderUnitsOf(infos), askOwner(selected), closedShown+olderExtra)
	recs = shownRecords(recs, older, show)
	rows := make([]sessionRow, 0, len(recs))
	needs := a.runNeeds.byRun(workspaceID)
	graphs := a.graphState(ctx, workspaceID, infos, runs)
	index := infoIndex(infos)
	runRows := make(map[string]*agentsapi.RunRow, len(graphs.runs))
	for i := range graphs.runs {
		runRows[graphs.runs[i].ID] = &graphs.runs[i]
	}
	nest := reviewNests(recs)
	for _, rec := range recs {
		row := a.sessionRow(ctx, rec, children[rec.ID])
		row.CloseAsk = a.closeAsk(rec, kids).Message
		if i, ok := index[rec.ID]; ok {
			info := &infos[i]
			if info.PausedUntil != nil {
				row.Group, row.Until = info.Group, *info.PausedUntil
			}
			row.Older = info.Older
			row.Owner = info.QueueOwner
		}
		row.attachNeeds(needs, nest)
		if rec.Run != nil {
			row.RunRow = runRows[rec.Run.ID]
		}
		rows = append(rows, row)
		if turnActive(rec) {
			p.tick.arm()
		}
	}
	if err := a.restoreCollapsed(ctx, workspaceID); err != nil {
		return err
	}
	if slices.Contains(slots, sheetSlot) {
		if err := a.push(ctx, p, workspaceID, sheetSlot, a.sheetTree(workspaceID, p)); err != nil {
			return err
		}
	}
	a.uiMu.Lock()
	collapsed := maps.Clone(p.collapsed)
	queue := p.queue
	search := sidebarSearch{query: p.query}
	closedExtra := p.closed
	dock := p.dock
	a.uiMu.Unlock()
	if search.query != "" {
		search.results = a.search(workspaceID, search.query)
	}
	plus := graphs.plus(dock, collapsed)
	plus.older = side
	tools := a.rowTools(ctx, workspace)
	plus.tools = &tools
	if plus.inboxMore, err = a.inboxMore(ctx, workspaceID); err != nil {
		return err
	}
	plus.picker = a.pickerButton(ctx, workspaceID)
	if err := a.push(ctx, p, workspaceID, sidebarSlot, sidebarView(rows, askOwner(selected), collapsed, time.Now(), home, groups, search, closedExtra, plus, inboxOf(infos))); err != nil {
		return err
	}
	f := &listFrame{selected: selected, queue: queue, all: all, children: children}
	if queue {
		f.rows = rows
	}
	if pageID(selected) {
		f.infos = infos
	}
	logError("render gates", a.renderGates(ctx, p, workspace, slots))
	if err := a.renderPanes(ctx, p, workspace, slots, f); err != nil {
		return err
	}
	p.frame = f
	return nil
}

func (a *app) renderPanes(ctx context.Context, p *workspaceUI, workspace pluginsdk.Workspace, slots []string, f *listFrame) (err error) {
	workspaceID, selected, queue := workspace.ID, f.selected, f.queue
	var shown *screen
	onScreen := map[string]bool{}
	defer func() {
		if err != nil {
			onScreen = nil
		}
		a.uiMu.Lock()
		p.onScreen = onScreen
		a.uiMu.Unlock()
	}()
	if slices.Contains(slots, mainSlot) {
		main := pickSessionView(workspace.Home, a.setupState(), len(f.all) == 0 && a.emptyFirst())
		if queue {
			q := a.openQueueScreen(workspaceID, f.rows, selected)
			q.Now = time.Now()
			main = openQueueView(q)
		} else if pageID(selected) {
			a.uiMu.Lock()
			back := p.back
			a.uiMu.Unlock()
			main = a.pageView(ctx, workspaceID, selected, back, f.infos)
		} else if s := a.session(selected); s != nil {
			sc := a.screen(ctx, workspaceID, s, f.children[selected])
			sc.Workspace, sc.Folders = workspace.Name, workspace
			sc.Back = a.reviewCrumb(ctx, workspaceID, sc.View.Session, sc.GateReview)
			sc.Crumb = a.repoCrumb(s)
			sc.Place = worktreeBadge(workspace, sc.View.Session.Worktree, sc.Branch)
			main, shown = mainView(sc), &sc
			onScreen[selected] = true
		}
		if err := a.push(ctx, p, workspaceID, mainSlot, main); err != nil {
			return err
		}
		aside := sdui.Empty("")
		askPage := askPageID(selected)
		if !queue && (!pageID(selected) || askPage) {
			if id := a.besideOf(workspaceID, askOwner(selected)); id != "" {
				if sc, ok := a.asideScreen(ctx, workspaceID, id, f.children[id]); ok {
					sc.Workspace, sc.Folders, sc.BesideDoc = workspace.Name, workspace, askPage
					aside = mainView(sc)
					onScreen[id] = a.asideOnScreen(workspaceID)
				}
			} else if shown != nil && shown.Guide.tour != nil && shown.Guide.tour.Shown {
				aside = sdui.WithAction(sdui.TourMap(shown.View.Session.ID+"/"+tourNode, *shown.Guide.tour), actTourOffer)
			}
		}
		if err := a.push(ctx, p, workspaceID, asideSlot, aside); err != nil {
			return err
		}
	}
	if slices.Contains(slots, splitSlot) {
		split := sdui.Empty("")
		if s := a.session(a.splitSession(workspaceID)); s != nil {
			id := s.snapshot().ID
			sc := a.screen(ctx, workspaceID, s, f.children[id])
			sc.Workspace, sc.Folders = workspace.Name, workspace
			sc.Crumb = a.repoCrumb(s)
			sc.Place = worktreeBadge(workspace, sc.View.Session.Worktree, sc.Branch)
			split = withSplitHide(mainView(sc), id)
			onScreen[id] = true
		}
		if err := a.push(ctx, p, workspaceID, splitSlot, split); err != nil {
			return err
		}
	}
	for _, slot := range []string{wikiChatSlot, codeSlot} {
		if slices.Contains(slots, slot) {
			sid, err := a.renderChat(ctx, p, workspace, f.all, f.children, shown, slot)
			if err != nil {
				return err
			}
			if sid != "" {
				onScreen[sid] = true
			}
		}
	}
	return nil
}

func withSplitHide(n sdui.Node, sid string) sdui.Node {
	n, _ = addSplitHide(n, sid)
	return n
}

func addSplitHide(n sdui.Node, sid string) (sdui.Node, bool) {
	if n.Type == "header" {
		hide := sdui.WithCorner(sdui.WithHint(sdui.WithIconOnly(sdui.WithVariant(sdui.WithClientAction(sdui.Button(sid+"/"+splitHideNode, splitHideLabel, "xmark"), sdui.ClientHideSplit), sdui.VariantGhost)), "cmd+w"))
		n.Children = append(slices.Clone(n.Children), hide)
		return n, true
	}
	for i, c := range n.Children {
		if next, ok := addSplitHide(c, sid); ok {
			n.Children = slices.Clone(n.Children)
			n.Children[i] = next
			return n, true
		}
	}
	return n, false
}

func (a *app) splitSession(workspaceID string) string {
	a.uiMu.Lock()
	split := a.screens[workspaceID].Split
	a.uiMu.Unlock()
	id, ok := strings.CutPrefix(split, contract.ScreenSession)
	if !ok {
		return ""
	}
	return a.successorOf(id)
}

func (a *app) successorOf(id string) string {
	for range maxHandoffHops {
		s := a.session(id)
		if s == nil {
			return id
		}
		next := s.snapshot().HandoffTo
		if next == "" || a.session(next) == nil {
			return id
		}
		id = next
	}
	return id
}

func (a *app) asideOnScreen(workspaceID string) bool {
	a.uiMu.Lock()
	screen := a.screens[workspaceID]
	a.uiMu.Unlock()
	return !screen.Known() || slices.ContainsFunc(asideSplitItems, screen.HasPrefix)
}

func (a *app) slots() []string {
	slots := []string{sidebarSlot, mainSlot, asideSlot, splitSlot, sheetSlot, gatesSidebarSlot, gatesMainSlot}
	if a.codePanel {
		slots = append(slots, codeSlot)
	}
	if a.wikiPanel {
		slots = append(slots, wikiChatSlot)
	}
	return slots
}

func (a *app) shownSlots(workspaceID string) []string {
	a.uiMu.Lock()
	present, section, watched, screen := a.present[workspaceID], a.sections[workspaceID], a.watched[workspaceID], a.screens[workspaceID]
	a.uiMu.Unlock()
	if !present {
		return nil
	}
	shown := func(id string) bool {
		return section == "" || section == id || slices.Contains(watched, id) || screen.ShowsPage(id)
	}
	slots := []string{sidebarSlot, sheetSlot}
	if shown(sectionID) || slices.ContainsFunc(sessionItems, screen.HasPrefix) {
		slots = append(slots, mainSlot, asideSlot)
	}
	if strings.HasPrefix(screen.Split, contract.ScreenSession) {
		slots = append(slots, splitSlot)
	}
	if shown(gatesSection) {
		slots = append(slots, gatesSidebarSlot, gatesMainSlot)
	}
	if a.codePanel && (shown(editorSection) || screen.HasPrefix(contract.ScreenNvim)) {
		slots = append(slots, codeSlot)
	}
	if a.wikiPanel && shown(wikiSection) {
		slots = append(slots, wikiChatSlot)
	}
	return slots
}

var (
	sessionItems    = []string{contract.ScreenSession, "aside:", "tour:", "ask:"}
	asideSplitItems = []string{"aside:", "ask:"}
)

const maxHandoffHops = 32

func (a *app) loadPresence(ctx context.Context) error {
	present, err := a.host.Presence(ctx)
	if err != nil {
		return err
	}
	for _, id := range present {
		if err := a.setPresent(ctx, id, true); err != nil {
			fmt.Fprintln(os.Stderr, "agents: presence:", err)
		}
	}
	return nil
}

func (a *app) presenceEvent(ctx context.Context, ev pluginsdk.Event) {
	var p contract.UIScreen
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.Workspace == "" {
		return
	}
	switch ev.Topic {
	case contract.TopicUIScreen:
		a.setScreen(p)
	case "ui.opened", "ui.idle":
		if err := a.setPresent(ctx, p.Workspace, ev.Topic == "ui.opened"); err != nil {
			fmt.Fprintln(os.Stderr, "agents: presence:", err)
		}
		if ev.Topic == "ui.opened" {
			go a.offerRepos(p.Workspace)
		}
	case "ui.section":
		a.setSection(p.Workspace, p.Section)
	}
	a.kick(p.Workspace)
}

func (a *app) setPresent(ctx context.Context, workspaceID string, on bool) error {
	if !on {
		a.uiMu.Lock()
		delete(a.present, workspaceID)
		a.uiMu.Unlock()
		return nil
	}
	screen, err := a.host.UIScreen(ctx, workspaceID)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	if a.goneWorkspaces[workspaceID] {
		return nil
	}
	a.present[workspaceID] = true
	if err == nil {
		a.sections[workspaceID] = screen.Section
		a.screens[workspaceID] = screen
	}
	return err
}

func (a *app) setScreen(screen contract.UIScreen) {
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	if a.goneWorkspaces[screen.Workspace] {
		return
	}
	if screen.Section != "" {
		a.sections[screen.Workspace] = screen.Section
	}
	a.screens[screen.Workspace] = screen
}

func (a *app) setWatched(workspaceID string, sections []string) {
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	if a.goneWorkspaces[workspaceID] {
		return
	}
	if len(sections) == 0 {
		delete(a.watched, workspaceID)
		return
	}
	a.watched[workspaceID] = sections
}

func (a *app) setSection(workspaceID, section string) {
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	if !a.goneWorkspaces[workspaceID] {
		a.sections[workspaceID] = section
	}
}

func (a *app) setEditorFile(f editorFile) bool {
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	if a.goneWorkspaces[f.Workspace] || a.editorFiles[f.Workspace] == f {
		return false
	}
	a.editorFiles[f.Workspace] = f
	return true
}

func (a *app) editorFile(workspaceID, root string) string {
	a.uiMu.Lock()
	f := a.editorFiles[workspaceID]
	a.uiMu.Unlock()
	if f.Path == "" || gitrepo.Canonical(f.Root) != gitrepo.Canonical(root) {
		return ""
	}
	return f.Path
}

func (a *app) sessionRow(ctx context.Context, rec record, children string) sessionRow {
	var branch string
	if rec.Night == "" {
		branch = a.branches.name(ctx, rec.Workspace, rec.Worktree)
	}
	row := sessionRow{Rec: rec, Notify: a.effectiveNotify(rec), Children: children, Branch: branchLabel(branch), Detached: detachedBranch(branch), Review: a.reviews.progress(rec.ID), Landing: a.landing(rec), Ungated: a.ungated(rec), AgentWords: rowAgentWords(rec)}
	if s := a.session(rec.ID); s != nil {
		row.Asking = s.asking()
		row.Started = s.turnStart()
		row.Rec.Asks = s.asks()
		if sum := s.permissionSummary(); sum != nil {
			row.Since = sum.At
		}
	}
	if at, ok := a.reminders.at(rec.Workspace, rec.ID); ok && rec.Reminding {
		row.Activity, row.Started = reminderActivity(at), time.Time{}
	}
	return row
}

func (a *app) screen(ctx context.Context, workspaceID string, s *session, children string) screen {
	if s.claimChangesCheck() {
		go a.refreshChanges(s)
	}
	sending := s.sendingEntry()
	v := s.view(0)
	a.withAskDocContent(&v, s)
	v.Session.AsksParent = a.asksParent(s, v.Session)
	v.Session = a.reminders.present(v.Session)
	if a.session(v.Session.HandoffFrom) == nil {
		v.Session.HandoffFrom = ""
	}
	continued := a.continuedOf(v.Session)
	if a.session(v.Session.HandoffTo) == nil {
		v.Session.HandoffTo = ""
	}
	queue := s.queued()
	pending := s.pendingIDs()
	detached := s.detached()
	changes, bases := s.hasChanges()
	sid := v.Session.ID
	st := a.sessionState(workspaceID, sid)
	parent, fromTitles := a.relatives(v)
	advisor := a.sessionAdvisor(ctx, v.Session)
	row := a.sessionRow(ctx, v.Session, children)
	if d := displayStatus(v.Session, children); d == statusDone || d == statusIdle {
		row.Owner = a.sessionQueueOwner(v.Session.Workspace, v.Session.ID)
	}
	ctxScreen := a.contextScreen(st, v.Session)
	current := s.currentTurn()
	open := s.openCard()
	kids := a.repoKids(v.Session)
	prefills := s.prefillsFor()
	pinned := a.pinnedStrip(v.Session)
	asides := a.optionAsides(v.Session)
	open.Asides = asides
	gateReview := a.reviewHead(ctx, v.Session)
	held := a.heldBlockOf(ctx, v.Session)
	calls := a.callLives(v.Session)
	a.uiMu.Lock()
	tourHidden := st.tourHidden
	a.uiMu.Unlock()
	guide := a.guideViewOf(s, tourHidden)
	sendBack := a.sendBackScreen(workspaceID, s, v)
	closeAsk := ""
	if v.Session.isAside() {
		closeAsk = a.closeAsk(v.Session, nil).Message
	}
	asideCount := 0
	if a.canAside(v.Session) {
		asideCount = a.liveAsides(sid)
	}
	forked := ""
	if f := a.session(v.Session.ForkedFrom); f != nil {
		forked = cmp.Or(f.snapshot().Title, "New session")
	}
	share := a.usage.sessionShare(a.spendTree().of(sid))
	weekResets := a.usage.snapshot().Windows[windowSevenDay].ResetsAt
	queueLine := a.queueLine(sid)
	linked := linkedWorktree(v.Session.Worktree)
	defaults := a.defaultsOf(ctx, v)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	st.open.prune(open.Items)
	if st.anchorTurn != current {
		st.anchor, st.anchorTurn = "", 0
	}
	needsAuth, cannotResume := a.recoveryLocked(v.Session)
	sc := screen{
		View:         v,
		HandoffLimit: a.contextLimit(),
		Pending:      pending,
		Anchor:       st.anchor,
		AnchorRev:    st.anchorRev,
		Expanded:     maps.Clone(st.expanded),
		Repos:        reposScreenData{Kids: kids, Choice: st.repos.clone()},
		RestoreNote:  st.restoreNote,
		Attachments:  slices.Clone(st.attachments),
		Queue:        queue,
		Sending:      sending,
		Composer:     sid + "/composer/" + strconv.Itoa(st.gen),
		Steers:       a.steers[v.Session.Agent],
		NeedsAuth:    needsAuth,
		SignInLabel:  a.signInLabelLocked(v.Session),
		Browsing:     a.browserAuth[v.Session.Agent] != nil,
		SignInFailed: a.signInFailed[v.Session.Agent],
		Continue:     cannotResume,
		Continued:    continued,
		Chain:        a.handoffChain(v.Session),
		SignIn:       st.signIn,
		NodeProblem:  a.nodeProblem,
		Installing:   a.installing[v.Session.Agent] && detached && !v.Session.closed(),
		Changes:      changes,
		EditorReview: a.editorReviewMode(),
		ReviewBases:  bases,
		ReviewBase:   st.reviewBase,
		Advisor:      advisor,
		Branch:       row.Branch,
		Parent:       parent,
		Children:     row.Children,
		Row:          row,
		Share:        share,
		WeekResets:   weekResets,
		QueueLine:    queueLine,
		Linked:       linked,
		Defaults:     defaults,
		Now:          time.Now(),
		FromTitles:   fromTitles,
		Context:      ctxScreen,
		Review:       row.Review,
		Open:         open,
		OpenDraft:    st.open.clone(),
		Prefills:     prefills,
		Pinned:       pinned,
		Asides:       asides,
		GateReview:   gateReview,
		Held:         held,
		Calls:        calls,
		Slot:         slotOnly(a.slotView(v.Session.ID)),
		Guide:        guide,
		SendBack:     sendBack,
		CloseAsk:     closeAsk,
		AsideCount:   asideCount,
		ForkedFrom:   forked,
		Suggestion:   a.suggestionFor(v.Session),
		NeedsYou:     a.firstRun.get().NeedsYou,
		OfferTurn:    a.offerTurn(sid),
	}
	sc.ReviewStates, sc.ReviewsOpen = a.reviews.cards(v.ReviewStates)
	shown := gateUnderCalls(openItemsLast(v.Entries))
	sc.Notes = turnNotes(v)
	rows := windowRows(sc, shown, sc.Notes)
	first, landed := st.window.resolve(rows, st.anchor != "")
	sc.WindowFirst = first
	if landed >= 0 {
		if id := rowNodeID(sc, shown, rows, landed); id != "" {
			st.anchor, st.anchorTurn = id, current
			st.anchorRev++
			sc.Anchor, sc.AnchorRev = st.anchor, st.anchorRev
		}
	}
	return sc
}

func (a *app) relatives(v transcriptView) (string, map[string]string) {
	title := func(id string) (string, bool) {
		s := a.session(id)
		if s == nil {
			return "", false
		}
		return cmp.Or(s.snapshot().Title, "New session"), true
	}
	parent := ""
	if v.Session.ParentSession != "" {
		parent, _ = title(v.Session.ParentSession)
	}
	titles := map[string]string{}
	for _, en := range v.Entries {
		if _, done := titles[en.From]; en.From == "" || en.From == unknownCaller || done {
			continue
		}
		if t, ok := title(en.From); ok {
			titles[en.From] = t
		}
	}
	return parent, titles
}

func (a *app) push(ctx context.Context, p *workspaceUI, workspaceID, slot string, n sdui.Node) error {
	raw, err := json.Marshal(n)
	if err != nil {
		return err
	}
	if bytes.Equal(p.sent[slot], raw) {
		return nil
	}
	if _, err := a.host.RenderJSON(ctx, workspaceID, slot, raw); err != nil {
		return err
	}
	p.sent[slot] = raw
	return nil
}

func (a *app) resolveSelected(ctx context.Context, workspaceID string, recs []record) (string, error) {
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	restored, selected := p.restored, p.selected
	a.uiMu.Unlock()
	if !restored {
		var stored string
		if _, err := a.host.StorageGet(ctx, selectedKey+workspaceID, &stored); err != nil {
			return "", err
		}
		a.uiMu.Lock()
		restored, selected = p.restored, stored
		if restored {
			selected = p.selected
		}
		a.uiMu.Unlock()
	}
	resolved := selected
	if (!pageID(selected) || a.deadPage(ctx, workspaceID, selected)) && !slices.ContainsFunc(recs, func(r record) bool { return r.ID == selected }) {
		a.uiMu.Lock()
		back := p.back
		a.uiMu.Unlock()
		resolved = newestPick(recs)
		if pageID(selected) && slices.ContainsFunc(recs, func(r record) bool { return r.ID == back }) {
			resolved = back
		}
	}
	a.uiMu.Lock()
	if p.restored && p.selected != selected {
		resolved = p.selected
		a.uiMu.Unlock()
		return resolved, nil
	}
	p.restored, p.selected = true, resolved
	a.uiMu.Unlock()
	if resolved == selected && restored {
		return resolved, nil
	}
	return resolved, a.host.StorageSet(ctx, selectedKey+workspaceID, resolved)
}

func (a *app) selectSession(ctx context.Context, workspaceID, sid string) error {
	sid, err := a.resumeAskPage(ctx, workspaceID, sid)
	if err != nil {
		return err
	}
	if err := a.remember(ctx, workspaceID, sid); err != nil {
		return err
	}
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	p.restored, p.selected = true, sid
	if p.reviewFrom.Reviewer != sid {
		p.reviewFrom = reviewTrail{}
	}
	a.uiMu.Unlock()
	if err := a.host.StorageSet(ctx, selectedKey+workspaceID, sid); err != nil {
		return err
	}
	if s := a.session(sid); s != nil {
		a.openOnSelect(s)
	}
	open := map[string]bool{}
	if a.older(workspaceID, sid) {
		open[olderKey] = false
	}
	seen := map[string]bool{sid: true}
	for s := a.session(sid); s != nil; {
		rec := s.snapshot()
		if rec.Run != nil {
			open[expandPrefix+runPrefix+rec.Run.ID] = false
		}
		parent := rec.ParentSession
		if rec.isAside() {
			open[asidesKey+parent] = false
		}
		if parent == "" && rec.restricted() && !rec.closed() {
			a.uiMu.Lock()
			p.dock = dockService
			a.uiMu.Unlock()
		}
		if parent == "" || seen[parent] {
			break
		}
		seen[parent] = true
		open[expandPrefix+parent] = false
		s = a.session(parent)
	}
	if s := a.session(sid); s != nil && s.snapshot().taskFinished() {
		if err := a.restoreCollapsed(ctx, workspaceID); err != nil {
			return err
		}
		a.uiMu.Lock()
		once := p.collapsed[finishedKey+sid]
		a.uiMu.Unlock()
		if !once {
			open[finishedKey+sid], open[expandPrefix+sid] = true, true
		}
	}
	return a.setCollapsed(ctx, workspaceID, open)
}

func (a *app) older(workspaceID, sid string) bool {
	_, ok := a.olderShown(workspaceID, a.list(workspaceID))[sid]
	return ok
}

func (a *app) reveal(ctx context.Context, workspaceID, sid string) error {
	if err := a.selectSession(ctx, workspaceID, sid); err != nil {
		return err
	}
	a.setSection(workspaceID, sectionID)
	if err := a.render(ctx, workspaceID); err != nil {
		return err
	}
	return a.focusComposer(ctx, workspaceID, sid)
}

func (a *app) focusComposer(ctx context.Context, workspaceID, sid string) error {
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	selected := p.selected
	a.uiMu.Unlock()
	if askPageID(selected) && askOwner(selected) == askOwner(sid) {
		return a.host.Focus(ctx, workspaceID, sectionID, mainSlot)
	}
	return a.host.FocusNode(ctx, workspaceID, sectionID, mainSlot, sid+"/composer")
}

func (a *app) anchorTurn(workspaceID string, s *session, turn int) error {
	v := s.view(turn)
	i := slices.IndexFunc(v.Entries, func(en *entry) bool { return en.Kind == entryUser && en.Turn == turn })
	if i < 0 {
		return fmt.Errorf("%w: %d", errNoTurn, turn)
	}
	sid := v.Session.ID
	st := a.sessionState(workspaceID, sid)
	current := s.currentTurn()
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	st.anchor, st.anchorTurn = sid+"/msg/"+entryUser+"/"+v.Entries[i].ID, current
	st.anchorRev++
	st.window.reveal = entryKey(v.Entries[i])
	return nil
}

func (a *app) restoreCollapsed(ctx context.Context, workspaceID string) error {
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	folds := p.folds
	a.uiMu.Unlock()
	if folds {
		return nil
	}
	var stored map[string]bool
	if _, err := a.host.StorageGet(ctx, collapsedKey+workspaceID, &stored); err != nil {
		return err
	}
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	if !p.folds {
		maps.Copy(stored, p.collapsed)
		if stored != nil {
			p.collapsed = stored
		}
		p.folds = true
	}
	return nil
}

func (a *app) setCollapsed(ctx context.Context, workspaceID string, keys map[string]bool) error {
	if err := a.restoreCollapsed(ctx, workspaceID); err != nil {
		return err
	}
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	changed := false
	for k, v := range keys {
		if old, ok := p.collapsed[k]; !ok || old != v {
			p.collapsed[k], changed = v, true
		}
	}
	collapsed := maps.Clone(p.collapsed)
	a.uiMu.Unlock()
	if !changed {
		return nil
	}
	return a.host.StorageSet(ctx, collapsedKey+workspaceID, collapsed)
}

func (a *app) recoveryLocked(rec record) (needsAuth, cannotResume bool) {
	_, needsAuth = a.auth[rec.ID]
	needsAuth = needsAuth || rec.SignIn != ""
	resumable, known := a.resumable[rec.Agent]
	return needsAuth, rec.AgentSessionID != "" && (a.noResume[rec.ID] || known && !resumable)
}

func (a *app) setNoResume(sid string, on bool) {
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	if on {
		a.noResume[sid] = true
		return
	}
	delete(a.noResume, sid)
}

func (a *app) installingFor(agentID string) func(bool) {
	return func(on bool) { a.setInstalling(agentID, on) }
}

func (a *app) setInstalling(agentID string, on bool) {
	a.uiMu.Lock()
	if on {
		a.installing[agentID] = true
	} else {
		delete(a.installing, agentID)
	}
	a.agentsChanged()
	workspaces := slices.Collect(maps.Keys(a.ui))
	a.uiMu.Unlock()
	for _, id := range workspaces {
		a.kick(id)
	}
}

func (a *app) setNodeProblem(err error) {
	text := ""
	var nv npm.VersionError
	if errors.As(err, &nv) {
		text = nv.Error()
	}
	a.uiMu.Lock()
	a.nodeProblem = text
	a.uiMu.Unlock()
}

func (a *app) sidebarAgents(ctx context.Context, root string) []catalogEntry {
	list, err := a.agentList(ctx, catalogArgs{Root: root})
	if err != nil {
		return nil
	}
	return list.Agents
}
