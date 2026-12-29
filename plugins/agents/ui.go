package main

import (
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
	"clubmate/plugins/agents/internal/claudectx"
	"clubmate/plugins/agents/internal/limits"
	"clubmate/plugins/agents/internal/repocache"
	"clubmate/plugins/agents/internal/runtime"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/gitrepo"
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
	slowRender     = time.Second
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
	nodeProblem    string
	resumable      map[string]bool
	forks          map[string]bool
	steers         map[string]bool
	noResume       map[string]bool
	defaults       defaultCache
	present        map[string]bool
	sections       map[string]string
	watched        map[string][]string
	screens        map[string]contract.UIScreen
	editorFiles    map[string]map[string]editorapi.File
	currentReviews map[string]map[string]string
}

type workspaceUI struct {
	render      sync.Mutex
	sent        map[string][]byte
	throttle    *throttle
	activities  *throttle
	tick        *ticker
	settle      *ticker
	listDue     atomic.Bool
	onScreen    map[string]bool
	selected    string
	query       string
	more        map[string]int
	restored    bool
	collapsed   map[string]bool
	sourceRows  map[string]string
	folds       bool
	picker      pickerState
	refused     refusedNew
	sessions    map[string]*sessionUI
	focusAfter  string
	focusFor    string
	chat        map[string]chatEntry
	chatRead    bool
	folder      *folderSheet
	archive     *archiveSheet
	cleanup     *cleanupSheet
	repos       *reposSheet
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
}

type sessionUI struct {
	window      transcriptWindow
	expanded    map[string]bool
	attachments []pendingAttachment
	nextID      int
	gen         int
	signIn      string
	anchor      string
	anchorTurn  int
	anchorRev   int
	anchorBy    anchorSource
	restoreNote string
	sendBack    *sendBackDraft

	context         bool
	contextSelected string
	contextOpen     map[string]bool
	contextReader   *claudectx.Reader
	contextOff      map[string]string

	discussBoard string
	talk         talkDock

	resultTurn int
	resultJump bool
	foldRev    int
}

func newUIState() uiState {
	return uiState{
		ui: map[string]*workspaceUI{}, goneWorkspaces: map[string]bool{}, reposChecked: map[string]bool{}, auth: map[string]authCommand{}, signIns: map[string]string{},
		resumable: map[string]bool{}, forks: map[string]bool{}, steers: map[string]bool{}, noResume: map[string]bool{},
		present: map[string]bool{}, sections: map[string]string{}, watched: map[string][]string{}, screens: map[string]contract.UIScreen{}, editorFiles: map[string]map[string]editorapi.File{},
		currentReviews: map[string]map[string]string{},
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
		a.chatRoutes.changed(a.host.Own("redraw after a change"), workspaceID, "")
		a.flowNeedsMoved(workspaceID)
	}
}

func (a *app) kickStream(workspaceID, sid string) {
	if a.goneWorkspace(workspaceID) {
		return
	}
	a.chatRoutes.changed(a.host.Own("redraw after a change"), workspaceID, sid)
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
	delete(a.chatRoutes.frames, workspaceID)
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
	a.cardNeeds.people.Forget(workspaceID)
	if a.notes != nil {
		a.notes.cardsListed(cardList{workspace: workspaceID})
	}
	a.flows.KeepReads(workspaceID, nil)
	a.folders.ResetOwners(workspaceID)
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
		go agentPages{a}.refreshRepos(p.ID)
		if err := a.render(ctx, p.ID); err != nil {
			fmt.Fprintln(os.Stderr, "agents: render:", err)
		}
	}
}

func (a *app) renderLogged(workspaceID string) {
	renderFailed(a.workspaceState(workspaceID), a.render(a.host.Own("redraw after a change"), workspaceID))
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

func renderFailed(p *workspaceUI, err error) {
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
	if a.host != nil {
		return a.host.Invalidate(ctx, workspaceID, routeList, nil)
	}
	return nil
}

func (a *app) renderDue(workspaceID string, p *workspaceUI) {
	if p.listDue.Swap(false) {
		a.chatRoutes.refresh(a.host.Own("redraw after a change"), workspaceID)
		renderFailed(p, a.render(a.host.Own("redraw after a change"), workspaceID))
		return
	}
	a.chatRoutes.refresh(a.host.Own("redraw after a change"), workspaceID)
}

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
		if from := a.setScreen(p); from != "" {
			a.rememberKeys(p.Workspace, from)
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
	a.uiMu.Lock()
	if a.goneWorkspaces[workspaceID] {
		a.uiMu.Unlock()
		return nil
	}
	a.present[workspaceID] = true
	a.uiMu.Unlock()
	return nil
}

func (a *app) setScreen(screen contract.UIScreen) string {
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	if a.goneWorkspaces[screen.Workspace] {
		return ""
	}
	if screen.Section != "" {
		a.sections[screen.Workspace] = screen.Section
	}
	old := a.screens[screen.Workspace]
	from, to := keysTarget(old), keysTarget(screen)
	a.screens[screen.Workspace] = screen
	if to == "" || from == to {
		return ""
	}
	return from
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
	row := sessionRow{Rec: &rec, Notify: a.effectiveNotify(rec), Children: children, Branch: repocache.Label(branch), Detached: repocache.Detached(branch), Review: a.reviews.shown(rec.ID, a.editors.State()), Landing: a.landing(rec), Ungated: a.ungated(rec), AgentWords: rowAgentWords(rec)}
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

// chatFacts is what a session has to show, the same for every client.
func (a *app) chatFacts(ctx context.Context, workspaceID string, s *session, children string) screen {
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
	queue := slices.DeleteFunc(s.queued(), func(q queuedPrompt) bool { return q.Steering && !q.AfterTool })
	pending := s.pendingIDs()
	detached := s.detached()
	sid := v.Session.ID
	st := a.sessionState(workspaceID, sid)
	parent, fromTitles := a.relatives(v)
	row := a.sessionRow(ctx, v.Session, children)
	if d := displayStatus(v.Session, children); d == statusDone || d == statusIdle {
		row.Owner = a.sessionQueueOwner(v.Session.Workspace, v.Session.ID)
	}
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
	closeAsk := ""
	if v.Session.isAside() {
		closeAsk = a.closeAsk(v.Session, nil).Message
	}
	share := a.usage.SessionShare(a.spendTree().Of(sid))
	work := a.setupChecks.work.Facts(agentOf(v.Session).ID())
	weekResets := a.usage.Snapshot().Windows[limits.SevenDay].ResetsAt
	queueLine := a.queueLine(sid)
	defaults := a.defaultsOf(ctx, v)
	below := a.cardsBelow(v.Session)
	var talkNeed needEntry
	if talk := v.Session.cardTalk(); talk != nil {
		talkNeed = a.cardNeeds.asking(workspaceID, talk.Card.ID)
	}
	askPeople := a.cardNeeds.people.people.HasOthers(workspaceID, "")
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	needsAuth, cannotResume := a.recoveryLocked(v.Session)
	sc := screen{
		AskPeople:    askPeople,
		View:         v,
		HandoffLimit: a.contextLimit(),
		Pending:      pending,
		TalkNeed:     talkNeed,
		Repos:        reposScreenData{Kids: kids},
		RestoreNote:  st.restoreNote,
		Queue:        queue,
		Sending:      sending,
		Steers:       a.steers[v.Session.Agent],
		NeedsAuth:    needsAuth,
		SignInLabel:  a.signInLabelLocked(v.Session),
		Browsing:     work.SignIn != runtime.SignInNone,
		SignInFailed: work.SignInFailed,
		Continue:     cannotResume,
		Continued:    continued,
		SignIn:       st.signIn,
		NodeProblem:  a.nodeProblem,
		Installing:   work.Installing && detached && !v.Session.closed(),
		Editors:      a.editors.State(),
		Branch:       row.Branch,
		Parent:       parent,
		Below:        below,
		Children:     row.Children,
		Row:          row,
		Share:        share,
		WeekResets:   weekResets,
		QueueLine:    queueLine,
		Defaults:     defaults,
		Now:          time.Now(),
		FromTitles:   fromTitles,
		Review:       row.Review,
		Open:         open,
		Prefills:     prefills,
		Pinned:       pinned,
		Asides:       asides,
		GateReview:   gateReview,
		Held:         held,
		Calls:        calls,
		Slot:         slotOnly(a.resources.View(v.Session.ID)),
		CloseAsk:     closeAsk,
		Suggestion:   a.firstSteps.suggestionFor(v.Session),
		NeedsYou:     a.firstSteps.firstRun.get().NeedsYou,
		OfferTurn:    a.firstSteps.offerTurn(sid),
		Result:       result,
	}
	sc.ReviewStates, sc.ReviewsOpen = a.reviews.cards(v.ReviewStates)
	sc.Notes = turnNotes(v)
	result.replaceNotes(sc.Notes, v.Turns)
	return sc
}

// screen is chatFacts with what an old pane keeps on the server for its client. It goes with the last of these panes.
func (a *app) screen(ctx context.Context, workspaceID string, s *session, children string) screen {
	sc := a.chatFacts(ctx, workspaceID, s, children)
	rec := sc.View.Session
	st, current := a.sessionState(workspaceID, rec.ID), s.currentTurn()
	sc.SendBack = a.sendBackScreen(workspaceID, s, sc.View)
	sc.Context, sc.Linked = a.contextScreen(st, rec), linkedWorktree(rec.Worktree)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	sc.DiscussBoard, sc.TalkDock = st.discussBoard, st.talk
	if st.anchorTurn != current {
		st.anchor, st.anchorTurn, st.anchorBy = "", 0, anchoredByJump
	}
	sc.Expanded, sc.Attachments = maps.Clone(st.expanded), slices.Clone(st.attachments)
	sc.Composer = rec.ID + "/composer/" + strconv.Itoa(st.gen)
	shown := gateUnderCalls(openItemsLast(sc.View.Entries))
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

func (a *app) selectSession(ctx context.Context, workspaceID, sid string) error {
	_, err := a.lookup(workspaceID, askOwner(sid))
	return err
}

type sessionPick func(ctx context.Context, workspaceID, sid string) error

func (a *app) reveal(ctx context.Context, workspaceID, sid string, pick sessionPick) error {
	if pluginsdk.RemoteApp(ctx) || goesToPage(ctx, sid) {
		return nil
	}
	if err := pick(ctx, workspaceID, sid); err != nil {
		return err
	}
	a.setSection(workspaceID, sectionID)
	if err := a.render(ctx, workspaceID); err != nil {
		return err
	}
	return a.focusChat(ctx, workspaceID, sid, composerNode)
}

// focusChat shows a node of a session on the client that asked. A page of an ask document is still an old pane.
func (a *app) focusChat(ctx context.Context, workspaceID, sid, node string) error {
	sid = askOwner(sid)
	_, err := a.host.OpenPlace(ctx, contract.ClientOpenParams{Place: contract.Place{Workspace: workspaceID, Route: routeSession, Params: sdui.Params{paramSession: sid}, Node: sid + node}})
	return err
}

func (s *session) turnPrompt(turn int) *entry {
	for _, en := range s.view(turn).Entries {
		if en.Kind == entryUser && en.Turn == turn {
			return en
		}
	}
	return nil
}

func (a *app) anchorTurn(workspaceID string, s *session, turn int) error {
	en := s.turnPrompt(turn)
	if en == nil {
		return fmt.Errorf("%w: %d", errNoTurn, turn)
	}
	a.anchorEntry(workspaceID, s, en)
	return nil
}

func (a *app) anchorEntry(workspaceID string, s *session, en *entry) {
	rec := s.snapshot()
	sid := rec.ID
	st := a.sessionState(workspaceID, sid)
	current := s.currentTurn()
	open := s.openCard()
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	if en.Kind == entryOpenItems && slices.Contains(open.Entries, en.ID) {
		if rec.Status != statusWaiting {
			st.jumpToOpen(sid, open.Entry, current)
			return
		}
		en = &entry{Kind: entryOpenItems, ID: open.Entry}
	}
	st.anchor, st.anchorTurn, st.anchorBy = entryNodeID(sid, en), current, anchoredByJump
	st.anchorRev++
	st.window.reveal = entryKey(en)
}

func (a *app) setCollapsed(ctx context.Context, workspaceID string, keys map[string]bool) error {
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	changed := false
	for k, v := range keys {
		if old, ok := p.collapsed[k]; !ok || old != v {
			p.collapsed[k], changed = v, true
		}
	}
	a.uiMu.Unlock()
	if !changed {
		return nil
	}
	return nil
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
