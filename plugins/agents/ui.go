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
	"sync"
	"sync/atomic"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/agent/npm"
	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/agents/internal/claudectx"
	"clubmate/plugins/agents/internal/limits"
	"clubmate/plugins/agents/internal/repocache"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/wikiapi"
)

const (
	sidebarSlot     = "agents.sidebar"
	mainSlot        = "agents.main"
	sectionID       = "agents"
	codeSlot        = "editor-nvim.chat"
	editorSection   = "editor-nvim"
	wikiChatSlot    = "wiki.chat"
	wikiSection     = "wiki"
	factorySection  = "factory"
	factoryChatSlot = "factory.chat"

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
	renderFor      time.Duration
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
	editorFiles    map[string]map[string]editorapi.File
	currentReviews map[string]map[string]string
	wikiPages      map[string]wikiapi.Page
}

type workspaceUI struct {
	render      sync.Mutex
	sent        map[string][]byte
	pushed      map[string]time.Time
	throttle    *throttle
	activities  *throttle
	tick        *ticker
	settle      *ticker
	listDue     atomic.Bool
	viewsDue    atomic.Bool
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
	focusFor    string
	queueCard   string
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
	pageJump    settingsJump
	prevSet     bool
	askLeftMu   sync.Mutex
	askLeft     map[string]string
	askLeftSet  bool
	reviewFrom  reviewTrail
	beside      map[string]string
	focusNode   asideFocus
	askFocus    askFocusAt
	away        awayUI
	awayPhone   awayUI
	times       map[timesPlace]timesState
	timesPage   string
	shown       sessionsOnScreen
	shownSet    bool
	foldDue     map[string]bool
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
	anchorBy     anchorSource
	open         openDraft
	openPrefills map[string]elicitPrefill
	repos        reposChoice
	restoreNote  string
	sendBack     *sendBackDraft

	context         bool
	contextSelected string
	contextOpen     map[string]bool
	contextReader   *claudectx.Reader
	contextOff      map[string]string

	discussBoard string

	resultTurn int
	resultJump bool
	foldRev    int
}

func newUIState() uiState {
	return uiState{
		ui: map[string]*workspaceUI{}, goneWorkspaces: map[string]bool{}, reposChecked: map[string]bool{}, auth: map[string]authCommand{}, signIns: map[string]string{}, browserAuth: map[string]context.CancelFunc{}, installing: map[string]bool{}, signInFailed: map[string]string{},
		resumable: map[string]bool{}, forks: map[string]bool{}, steers: map[string]bool{}, noResume: map[string]bool{}, advisors: map[string]string{},
		present: map[string]bool{}, sections: map[string]string{}, watched: map[string][]string{}, screens: map[string]contract.UIScreen{}, editorFiles: map[string]map[string]editorapi.File{},
		currentReviews: map[string]map[string]string{}, wikiPages: map[string]wikiapi.Page{},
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
		p.activities = newThrottle(c, renderEvery, func() { a.publishActivities(workspaceID) })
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
		p := a.workspaceState(workspaceID)
		p.kick()
		p.activities.kick()
		a.flowNeedsMoved(workspaceID)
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

func (u *uiState) goneWorkspace(workspaceID string) bool {
	u.uiMu.Lock()
	defer u.uiMu.Unlock()
	return u.goneWorkspaces[workspaceID]
}

func (u *uiState) presentSpaces(names map[string]string) map[string]string {
	u.uiMu.Lock()
	defer u.uiMu.Unlock()
	maps.DeleteFunc(names, func(id, _ string) bool { return u.goneWorkspaces[id] })
	return names
}

func (u *uiState) openSpaces() []string {
	u.uiMu.Lock()
	defer u.uiMu.Unlock()
	return slices.Collect(maps.Keys(u.ui))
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
	delete(a.reminders.repeats, workspaceID)
	a.reminders.mu.Unlock()
	a.runNeeds.mu.Lock()
	delete(a.runNeeds.byWS, workspaceID)
	delete(a.runNeeds.answered, workspaceID)
	a.runNeeds.mu.Unlock()
	a.cardNeeds.forget(workspaceID)
	if a.notes != nil {
		a.notes.cardsListed(cardList{workspace: workspaceID})
	}
	a.flows.Forget(workspaceID)
	a.tools.forget(workspaceID)
	if p != nil {
		p.throttle.stop()
		p.activities.stop()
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
	a.renderFailed(a.workspaceState(workspaceID), a.render(context.Background(), workspaceID))
}

func (u *uiState) renderBudget() time.Duration {
	return cmp.Or(u.renderFor, renderTimeout)
}

func joinErrs(errs []error) error {
	var out []error
	seen := map[string]bool{}
	for _, err := range errs {
		if err != nil && !seen[err.Error()] {
			seen[err.Error()] = true
			out = append(out, err)
		}
	}
	return errors.Join(out...)
}

func (a *app) renderFailed(p *workspaceUI, err error) {
	if err == nil {
		return
	}
	fmt.Fprintln(os.Stderr, "agents: render:", err)
	if errors.Is(err, context.DeadlineExceeded) {
		p.listDue.Store(true)
		p.settle.arm()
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
	if p.viewsDue.Swap(false) {
		a.renderFailed(p, a.renderNewViews(context.Background(), workspaceID, p))
	}
	if p.listDue.Swap(false) {
		a.renderFailed(p, a.render(context.Background(), workspaceID))
		return
	}
	a.renderFailed(p, a.renderStream(context.Background(), workspaceID, p))
}

func (a *app) renderStream(ctx context.Context, workspaceID string, p *workspaceUI) error {
	slots := a.shownSlots(workspaceID)
	if len(slots) == 0 {
		return nil
	}
	p.render.Lock()
	defer p.render.Unlock()
	ctx, cancel := context.WithTimeout(ctx, a.renderBudget())
	defer cancel()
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
	ctx, cancel := context.WithTimeout(ctx, a.renderBudget())
	defer cancel()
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
	treeSel := a.treeSelection(workspaceID, selected)
	side, show := olderSidebar(olderUnitsOf(infos), askOwner(treeSel), closedShown+olderExtra)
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
	var errs []error
	if slices.Contains(slots, sheetSlot) {
		errs = append(errs, a.push(ctx, p, workspaceID, sheetSlot, a.sheetTree(workspaceID, p)))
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
	plus.away = awayEntryOf(a.news.View(workspaceID))
	tools := a.rowTools(workspace)
	plus.tools = &tools
	folders := a.spaceFolders(ctx, workspace)
	plus.label = folders.label
	errs = append(errs, a.push(ctx, p, workspaceID, foldersSlot, foldersView(workspace, folders, folders.uses(rows, groups), tools)))
	if plus.inboxMore, err = a.inboxMore(ctx, workspaceID); err != nil {
		return joinErrs(append(errs, err))
	}
	plus.picker = a.pickerButton(ctx, workspaceID)
	errs = append(errs, a.push(ctx, p, workspaceID, sidebarSlot, sidebarView(rows, askOwner(treeSel), collapsed, time.Now(), home, groups, search, closedExtra, plus, inboxOf(infos))))
	if ctx.Err() != nil {
		return joinErrs(errs)
	}
	f := &listFrame{selected: selected, queue: queue, all: all, children: children, rows: rows, infos: infos}
	logError("render gates", a.renderGates(ctx, p, workspace, slots))
	logError("render times", a.renderTimes(ctx, p, workspace, slots))
	errs = append(errs, a.renderPanes(ctx, p, workspace, slots, f))
	if err := joinErrs(errs); err != nil {
		return err
	}
	p.frame = f
	return nil
}

func (a *app) renderPanes(ctx context.Context, p *workspaceUI, workspace pluginsdk.Workspace, slots []string, f *listFrame) (err error) {
	workspaceID, selected, queue := workspace.ID, f.selected, f.queue
	ui := a.shownScreen(workspaceID)
	rendered := map[string]*renderedView{}
	onScreen := map[string]bool{}
	var errs []error
	defer func() {
		if err != nil {
			onScreen = nil
		}
		a.uiMu.Lock()
		p.onScreen = onScreen
		a.uiMu.Unlock()
	}()
	for _, slot := range slots {
		if _, _, ok := parseViewSlot(slot); !ok {
			continue
		}
		if err := a.renderView(ctx, p, workspace, f, slot, rendered, onScreen); err != nil {
			errs = append(errs, err)
		}
	}
	if slices.Contains(slots, mainSlot) {
		main := pickSessionView(workspace.Home, a.setupChecks.setupState(), len(f.all) == 0 && a.firstSteps.emptyFirst())
		if queue {
			q := a.openQueueScreen(workspaceID, f.rows, a.queueCurrent(workspaceID, selected))
			q.Now = time.Now()
			main = openQueueView(q)
		} else if timesPageOf(selected) {
			main = a.timesNode(workspace, timesPlace{page: selected})
		} else if pageID(selected) {
			a.uiMu.Lock()
			back := p.back
			a.uiMu.Unlock()
			main = a.pageView(ctx, workspaceID, selected, back, f.infos, sdui.HStack)
		} else if view, ok := rendered[selected]; ok {
			main = view.node
		} else if s := a.session(selected); s != nil {
			sc := a.sessionScreen(ctx, workspace, f, s)
			sc.Back = a.reviewCrumb(ctx, workspaceID, sc.View.Session, sc.GateReview)
			main = mainView(sc)
			rendered[selected] = &renderedView{screen: &sc, node: main}
			onScreen[selected] = true
		}
		errs = append(errs, a.push(ctx, p, workspaceID, mainSlot, main))
	}
	if slices.Contains(slots, awayMainSlot) {
		errs = append(errs, a.push(ctx, p, workspaceID, awayMainSlot, a.awayPageOf(workspaceID, true, "", f.infos).view()))
	}
	if slices.Contains(slots, asideSlot) {
		subject, subjectQueue := selected, queue
		if ui.HasViews() {
			subject, subjectQueue = keysSubject(ui)
		}
		aside := sdui.Empty("")
		askPage := askPageID(subject)
		if !subjectQueue && (!pageID(subject) || askPage) {
			if id := a.besideOf(workspaceID, askOwner(subject)); id != "" {
				if sc, ok := a.asideScreen(ctx, workspaceID, id, f.children[id]); ok {
					sc.Workspace, sc.Folders, sc.BesideDoc = workspace.Name, workspace, askPage
					aside = mainView(sc)
					onScreen[id] = a.asideOnScreen(workspaceID)
				}
			}
		}
		errs = append(errs, a.push(ctx, p, workspaceID, asideSlot, aside))
	}
	a.foldLeft(ctx, p, workspace, f, ui)
	a.dropViews(ctx, p, workspaceID, ui)
	if slices.Contains(slots, decideSlot) {
		if page, ok := a.flowPage(ctx, workspace, flowPhone); ok {
			errs = append(errs, a.push(ctx, p, workspaceID, decideSlot, page))
		}
	}
	if slices.Contains(slots, factoryChatSlot) {
		sid, err := a.renderFactoryChat(ctx, p, workspace, f)
		if err != nil {
			errs = append(errs, err)
		} else if sid != "" {
			onScreen[sid] = true
		}
	}
	for _, slot := range []string{wikiChatSlot, codeSlot} {
		if slices.Contains(slots, slot) {
			sid, err := a.renderChat(ctx, p, workspace, f.all, f.children, rendered[selected].screenOf(), slot)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if sid != "" {
				onScreen[sid] = true
			}
		}
	}
	return joinErrs(errs)
}

func (a *app) sessionScreen(ctx context.Context, workspace pluginsdk.Workspace, f *listFrame, s *session) screen {
	id := s.snapshot().ID
	sc := a.screen(ctx, workspace.ID, s, f.children[id])
	sc.Workspace, sc.Folders = workspace.Name, workspace
	sc.Fold = true
	sc.Crumb = a.repoCrumb(s)
	sc.Place = worktreeBadge(workspace, sc.View.Session.Worktree, sc.Branch)
	return sc
}

func (u *uiState) asideOnScreen(workspaceID string) bool {
	u.uiMu.Lock()
	screen := u.screens[workspaceID]
	u.uiMu.Unlock()
	return !screen.Known() || slices.ContainsFunc(asideSplitItems, screen.HasPrefix)
}

func (a *app) slots() []string {
	slots := []string{sidebarSlot, mainSlot, asideSlot, sheetSlot, foldersSlot, gatesSidebarSlot, gatesMainSlot, timesSidebarSlot, timesMainSlot, awayMainSlot}
	if a.codePanel {
		slots = append(slots, codeSlot)
	}
	if a.wikiPanel {
		slots = append(slots, wikiChatSlot)
	}
	if a.factoryPanel {
		slots = append(slots, factoryChatSlot)
	}
	return append(slots, decideSlot)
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
	slots := []string{sidebarSlot, sheetSlot, foldersSlot}
	if screen.HasViews() {
		for _, local := range screen.ViewLocals(sectionID) {
			slots = append(slots, viewSlot(local))
		}
		if shown(sectionID) {
			slots = append(slots, mainSlot)
		}
		if screen.KeysLocal(sectionID) != "" {
			slots = append(slots, asideSlot)
		}
	} else if shown(sectionID) || slices.ContainsFunc(sessionItems, screen.HasPrefix) {
		slots = append(slots, mainSlot, asideSlot)
	}
	if shown(gatesSection) {
		slots = append(slots, gatesSidebarSlot, gatesMainSlot)
	}
	if shown(awaySection) {
		slots = append(slots, awayMainSlot)
	}
	if section == timesSection || slices.Contains(watched, timesSection) || screen.ShowsPage(timesSection) {
		slots = append(slots, timesSidebarSlot, timesMainSlot)
	}
	if a.codePanel && (shown(editorSection) || screen.HasPrefix(contract.ScreenNvim)) {
		slots = append(slots, codeSlot)
	}
	if a.wikiPanel && shown(wikiSection) {
		slots = append(slots, wikiChatSlot)
	}
	if a.factoryPanel && shown(factorySection) {
		slots = append(slots, factoryChatSlot)
	}
	if a.flows.Pass(asking.FlowID{Workspace: workspaceID, Client: flowPhone}).Open && slices.Contains(watched, sectionID) {
		slots = append(slots, decideSlot)
	}
	return slots
}

var (
	sessionItems    = []string{contract.ScreenSession, "aside:", "ask:"}
	asideSplitItems = []string{"aside:", "ask:"}
)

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
		a.loadShown(ctx, p.Workspace)
		from, views, opened := a.setScreen(p)
		if from != "" {
			a.rememberKeys(p.Workspace, from)
		}
		a.sessionsOpened(opened)
		if views {
			state := a.workspaceState(p.Workspace)
			state.viewsDue.Store(true)
			state.throttle.now()
		}
	case "ui.opened", "ui.idle":
		if err := a.setPresent(ctx, p.Workspace, ev.Topic == "ui.opened"); err != nil {
			fmt.Fprintln(os.Stderr, "agents: presence:", err)
		}
		if ev.Topic == "ui.opened" {
			go a.offerRepos(p.Workspace)
			go a.warmFolders(p.Workspace)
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
	a.loadShown(ctx, workspaceID)
	a.uiMu.Lock()
	if a.goneWorkspaces[workspaceID] {
		a.uiMu.Unlock()
		return nil
	}
	a.present[workspaceID] = true
	var opened []string
	if err == nil {
		a.sections[workspaceID] = screen.Section
		a.screens[workspaceID] = screen
		opened = a.ui[workspaceID].openedLocked(a.saved(), workspaceID, screen)
	}
	a.uiMu.Unlock()
	a.sessionsOpened(opened)
	return err
}

func (a *app) setScreen(screen contract.UIScreen) (string, bool, []string) {
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	if a.goneWorkspaces[screen.Workspace] {
		return "", false, nil
	}
	if screen.Section != "" {
		a.sections[screen.Workspace] = screen.Section
	}
	old := a.screens[screen.Workspace]
	from, to := keysTarget(old), keysTarget(screen)
	a.screens[screen.Workspace] = screen
	opened := a.ui[screen.Workspace].openedLocked(a.saved(), screen.Workspace, screen)
	views := !slices.Equal(old.Views, screen.Views)
	if flowKept(old) && !flowKept(screen) {
		a.flows.End(asking.FlowID{Workspace: screen.Workspace, Client: flowMac})
	}
	if from == "" || to == "" || from == to {
		return "", views, opened
	}
	return from, views, opened
}

func (u *uiState) setWatched(workspaceID string, sections []string) {
	u.uiMu.Lock()
	defer u.uiMu.Unlock()
	if u.goneWorkspaces[workspaceID] {
		return
	}
	if len(sections) == 0 {
		delete(u.watched, workspaceID)
		return
	}
	u.watched[workspaceID] = sections
}

func (u *uiState) setSection(workspaceID, section string) {
	u.uiMu.Lock()
	defer u.uiMu.Unlock()
	if !u.goneWorkspaces[workspaceID] {
		u.sections[workspaceID] = section
	}
}

func (u *uiState) setEditorFile(f editorapi.File) bool {
	u.uiMu.Lock()
	defer u.uiMu.Unlock()
	root := gitrepo.Canonical(f.Root)
	if u.goneWorkspaces[f.Workspace] || u.editorFiles[f.Workspace][root] == f {
		return false
	}
	if u.editorFiles[f.Workspace] == nil {
		u.editorFiles[f.Workspace] = map[string]editorapi.File{}
	}
	u.editorFiles[f.Workspace][root] = f
	return true
}

func (u *uiState) editorFile(workspaceID, root string) string {
	u.uiMu.Lock()
	f := u.editorFiles[workspaceID][gitrepo.Canonical(root)]
	u.uiMu.Unlock()
	return f.Path
}

func (a *app) sessionRow(ctx context.Context, rec record, children string) sessionRow {
	var branch string
	if rec.Night == "" {
		branch = a.branches.Name(ctx, rec.Workspace, rec.Worktree)
	}
	row := sessionRow{Rec: &rec, Notify: a.effectiveNotify(rec), Children: children, Branch: repocache.Label(branch), Detached: repocache.Detached(branch), Review: a.reviews.progress(rec.ID), Landing: a.landing(rec), Ungated: a.ungated(rec), AgentWords: rowAgentWords(rec)}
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
	result := s.resultState(children)
	gateReview := a.reviewHead(ctx, v.Session)
	held := a.heldBlockOf(ctx, v.Session)
	calls := a.callLives(v.Session)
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
	share := a.usage.SessionShare(a.spendTree().Of(sid))
	weekResets := a.usage.Snapshot().Windows[limits.SevenDay].ResetsAt
	queueLine := a.queueLine(sid)
	linked := linkedWorktree(v.Session.Worktree)
	defaults := a.defaultsOf(ctx, v)
	below := a.cardsBelow(v.Session)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	st.open.prune(open.Items)
	if st.anchorTurn != current {
		st.anchor, st.anchorTurn, st.anchorBy = "", 0, anchoredByJump
	}
	needsAuth, cannotResume := a.recoveryLocked(v.Session)
	sc := screen{
		View:         v,
		HandoffLimit: a.contextLimit(),
		Pending:      pending,
		Anchor:       st.anchor,
		DiscussBoard: st.discussBoard,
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
		EditorReview: a.editorReviewMode(),
		Advisor:      advisor,
		Branch:       row.Branch,
		Parent:       parent,
		Below:        below,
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
		Slot:         slotOnly(a.resources.View(v.Session.ID)),
		SendBack:     sendBack,
		CloseAsk:     closeAsk,
		AsideCount:   asideCount,
		ForkedFrom:   forked,
		Suggestion:   a.firstSteps.suggestionFor(v.Session),
		NeedsYou:     a.firstSteps.firstRun.get().NeedsYou,
		OfferTurn:    a.firstSteps.offerTurn(sid),
		Result:       result,
	}
	sc.ReviewStates, sc.ReviewsOpen = a.reviews.cards(v.ReviewStates)
	shown := gateUnderCalls(openItemsLast(v.Entries))
	sc.Notes = turnNotes(v)
	result.replaceNotes(sc.Notes, v.Turns)
	rows := windowRows(sc, shown, sc.Notes)
	st.window.reveal = shownRow(rows, shown, st.window.reveal)
	st.anchorResult(&sc, current)
	first, landed := st.window.resolve(rows, st.anchor != "" && st.anchorBy == anchoredByJump)
	sc.WindowFirst = first
	if landed >= 0 {
		if id := rowNodeID(sc, shown, rows, landed); id != "" {
			st.anchor, st.anchorTurn, st.anchorBy = id, current, anchoredByJump
			st.anchorRev++
			sc.Anchor, sc.AnchorRev, sc.AnchorPinned = st.anchor, st.anchorRev, false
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
	raw, err := json.Marshal(n.ForSlot())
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
		if _, err := a.saved().Get(ctx, selectedKey+workspaceID, &stored); err != nil {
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
	return resolved, a.saved().Set(selectedKey+workspaceID, resolved)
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
	p.restored, p.selected, p.queueCard = true, sid, ""
	if p.reviewFrom.Reviewer != sid {
		p.reviewFrom = reviewTrail{}
	}
	a.uiMu.Unlock()
	if err := a.saved().Set(selectedKey+workspaceID, sid); err != nil {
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
	slot, page := a.focusSlot(workspaceID, sid)
	if page {
		return a.host.Focus(ctx, workspaceID, sectionID, slot)
	}
	return a.host.FocusNode(ctx, workspaceID, sectionID, slot, sid+"/composer")
}

func (a *app) anchorTurn(workspaceID string, s *session, turn int) error {
	v := s.view(turn)
	i := slices.IndexFunc(v.Entries, func(en *entry) bool { return en.Kind == entryUser && en.Turn == turn })
	if i < 0 {
		return fmt.Errorf("%w: %d", errNoTurn, turn)
	}
	sid := v.Session.ID
	s.showTranscript(true, true)
	st := a.sessionState(workspaceID, sid)
	current := s.currentTurn()
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	st.anchor, st.anchorTurn, st.anchorBy = sid+"/msg/"+entryUser+"/"+v.Entries[i].ID, current, anchoredByJump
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
	if _, err := a.saved().Get(ctx, collapsedKey+workspaceID, &stored); err != nil {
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
	return a.saved().Set(collapsedKey+workspaceID, collapsed)
}

func (u *uiState) recoveryLocked(rec record) (needsAuth, onlyHandoff bool) {
	_, needsAuth = u.auth[rec.ID]
	needsAuth = needsAuth || rec.SignIn != ""
	resumable, known := u.resumable[rec.Agent]
	cannotResume := rec.AgentSessionID != "" && (u.noResume[rec.ID] || known && !resumable)
	return needsAuth, cannotResume && handoffRefused(rec) == nil
}

func (u *uiState) setNoResume(sid string, on bool) {
	u.uiMu.Lock()
	defer u.uiMu.Unlock()
	if on {
		u.noResume[sid] = true
		return
	}
	delete(u.noResume, sid)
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

func (u *uiState) setNodeProblem(err error) {
	text := ""
	var nv npm.VersionError
	if errors.As(err, &nv) {
		text = nv.Error()
	}
	u.uiMu.Lock()
	u.nodeProblem = text
	u.uiMu.Unlock()
}

func (a *app) sidebarAgents(ctx context.Context, root string) []catalogEntry {
	list, err := a.agentList(ctx, catalogArgs{Root: root})
	if err != nil {
		return nil
	}
	return list.Agents
}
