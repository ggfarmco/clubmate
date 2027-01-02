package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/graphs"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/agents/internal/callpolicy"
	"clubmate/plugins/agents/internal/copyspend"
	"clubmate/plugins/agents/internal/docthreads"
	"clubmate/plugins/agents/internal/hub"
	"clubmate/plugins/agents/internal/imaging"
	"clubmate/plugins/agents/internal/limits"
	"clubmate/plugins/agents/internal/masking"
	"clubmate/plugins/agents/internal/neighbours"
	"clubmate/plugins/agents/internal/procgroups"
	"clubmate/plugins/agents/internal/repairs"
	"clubmate/plugins/agents/internal/repocache"
	"clubmate/plugins/agents/internal/resources"
	"clubmate/plugins/agents/internal/roles"
	"clubmate/plugins/agents/internal/runtime"
	"clubmate/plugins/agents/internal/selfrepo"
	"clubmate/plugins/agents/internal/starts"
	"clubmate/plugins/agents/internal/textsearch"
	"clubmate/plugins/agents/internal/transcript"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/delta"
	"clubmate/plugins/internal/docsapi"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/secretsapi"
)

const (
	callTimeout     = 10 * time.Second
	attachTimeout   = 2 * time.Minute
	refsTimeout     = 30 * time.Second
	checkpointLimit = 2 * time.Minute

	pluginChangedTopic = "plugin.changed"
)

var (
	errNoStateDir = errors.New("no plugin state dir")
	errNoSession  = errors.New("unknown agent session")
	errNoTurn     = errors.New("the session has no such turn")
	errClosed     = errors.New("the session is closed")

	errQuestionAnswered = errors.New("this question is already answered")
	errQuestionHeld     = errors.New("your answers to the ask doc are about to go: send this after them, or take them back")
	errQuestionBusy     = errors.New("another message is on its way to this session: send again in a moment")

	errWorktreeRemoved = errors.New("This session's worktree was removed (landed or deleted).")
)

type app struct {
	tools        worktreeTools
	host         *pluginsdk.Host
	envDrop      envDrop
	masks        masking.Book
	folders      repocache.Folders
	stateDir     string
	catalog      *catalog
	sendHold     time.Duration
	attachHold   time.Duration
	takeHold     time.Duration
	closeGate    string
	roundAfter   time.Duration
	olderAfter   time.Duration
	permHold     time.Duration
	loaded       chan struct{}
	quit         chan struct{}
	halting      atomic.Bool
	closeAfter   atomic.Int64
	handoffAt    atomic.Pointer[handoffRule]
	notes        *notifier
	groups       *procgroups.Groups
	wikiPanel    bool
	factoryPanel bool
	editors      *editorcall.Watcher
	usage        limits.Tracker
	branches     repocache.Branches
	baseCache    baseCache
	times        *timesKeeper
	unlandedMu   sync.Mutex
	unlandedSeen map[string]unlandedVerdict
	texts        textsearch.Index
	thumbs       imaging.Thumbs
	watchdog     watchdog
	overlaps     *neighbours.Cache
	roster       roster
	testSlots    testSlots
	reviews      *reviewBoard
	self         *selfrepo.Store
	news         *newsWire
	repairs      *repairs.Store
	roles        *roles.Book
	callPolicies *callpolicy.Policies
	codexService *runtime.Service
	readers      *runtime.Readers
	copySpend    *copyspend.Book
	docThreads   *docthreads.Service

	sessionRevs delta.Observed
	runNeeds    runNeeds
	cardNeeds   cardNeeds
	trustNeeds  trustNeeds
	flows       asking.Flows
	grants      *hub.Grants
	hubLog      *hub.Log
	hubFeed     *hub.Feed
	graphs      *graphs.Engine
	runSigsMu   sync.Mutex
	runSigs     map[string]map[string]string
	reminders   reminders
	taskLookups taskLookups
	openWake    chan struct{}
	inbox       inboxMemo
	ownerInbox  inboxMemo
	starts      starts.Book

	spawnMu    sync.Mutex
	asideMu    sync.Mutex
	leaving    map[string]int
	worktreeMu sync.Mutex
	connectMu  sync.Mutex
	askRefs    askRefCache
	askHolds   askHoldTimers
	cloners    map[string]bool
	landMu     sync.Mutex
	gateMu     sync.Mutex
	gatePrep   map[string]bool
	queues     landQueues
	resources  resources.Board

	gateTreeRun    func(ctx context.Context, workspaceID string, args map[string]any, out any) error
	gateStart      func(ctx context.Context, gr graphs.GateRun) (string, string, error)
	classify       func(ctx context.Context, by roles.Choice, prompt string) (string, error)
	gateRuns       sync.Map
	docsRun        func(ctx context.Context, id, workspaceID string, args map[string]any) error
	docRetry       time.Duration
	gateLogMu      sync.Mutex
	historyMu      sync.Mutex
	historyCache   map[string][]gateVerdict
	outcomesMu     sync.Mutex
	journaled      map[string][sha256.Size]byte
	liveGates      atomic.Pointer[map[string]bool]
	heldFacts      heldFacts
	pauses         gatePauses
	lastGates      atomic.Pointer[[]gateConfig]
	lastGatesSaved atomic.Bool
	lastGatesMu    sync.Mutex
	gatesGen       atomic.Uint64
	gatesCacheMu   sync.Mutex
	gatesCache     *[]gateConfig
	gatesCacheGen  uint64
	agentsGen      atomic.Uint64
	agentsCache    agentsCache
	rechecks       []time.Duration
	trustPoll      time.Duration
	trustPolls     sync.Map
	gateRepos      sync.Map
	hookMu         sync.Mutex
	hookPrimaries  sync.Map
	landWork       coalesced
	archiving      archiveClaims
	stopOnce       sync.Once

	memory      memoryHooks
	limitWait   limitWaits
	questions   *asking.Questions
	setupChecks setupChecks
	firstSteps  firstSteps
	secretAsks  secretAsks
	nightShift  nightShift
	chatRoutes  chatRoutes
	registry
	uiState
	waiters
}

type registry struct {
	mu       sync.Mutex
	sessions map[string]*session
	procs    map[string]*procSlot
	live     map[*agentProc]bool
	dropped  map[string]dropState
	closing  bool
}

type sectionRef struct {
	ID string `json:"id"`
}

func stampStderr() func() {
	r, w, err := os.Pipe()
	if err != nil {
		return func() {}
	}
	out := os.Stderr
	os.Stderr = w
	done := make(chan struct{})
	go func() {
		defer close(done)
		in := bufio.NewReader(r)
		for {
			line, err := in.ReadString('\n')
			if line != "" {
				fmt.Fprint(out, time.Now().Format("2006-01-02T15:04:05.000Z07:00 "), line)
				if !strings.HasSuffix(line, "\n") {
					fmt.Fprintln(out)
				}
			}
			if err != nil {
				return
			}
		}
	}()
	return func() {
		os.Stderr = out
		w.Close()
		<-done
	}
}

func main() {
	flush := stampStderr()
	a := &app{loaded: make(chan struct{}), quit: make(chan struct{}), openWake: make(chan struct{}, 1), watchdog: newWatchdog(), reviews: newReviewBoard(), registry: newRegistry(), uiState: newUIState(), roles: &roles.Book{}}
	a.classify = func(ctx context.Context, by roles.Choice, prompt string) (string, error) {
		return rolesPart(a).classify(ctx, by, prompt)
	}
	signal.Notify(make(chan os.Signal, 1), syscall.SIGTERM)
	err := pluginsdk.Run(pluginsdk.Plugin{Init: a.init, Command: a.command, Admit: admission{registry: &a.registry, loaded: a.loaded}.admit, BusEvent: a.busEvent, BusClosed: a.busClosed, Shutdown: a.shutdown})
	a.stopAll()
	flush()
	if err != nil {
		os.Exit(1)
	}
}

func newRegistry() registry {
	return registry{sessions: map[string]*session{}, procs: map[string]*procSlot{}, live: map[*agentProc]bool{}, dropped: map[string]dropState{}}
}

func startStages() func(stage string) {
	began := time.Now()
	last := began
	return func(stage string) {
		now := time.Now()
		fmt.Fprintf(os.Stderr, "agents: start: %s took %d ms, %d ms since the start\n", stage, now.Sub(last).Milliseconds(), now.Sub(began).Milliseconds())
		last = now
	}
}

func (a *app) pluginChanged(payload json.RawMessage) {
	var p struct {
		ID      string `json:"id"`
		Running bool   `json:"running"`
		Enabled bool   `json:"enabled"`
	}
	if json.Unmarshal(payload, &p) != nil {
		return
	}
	if !p.Running {
		go a.dropHomeNeeds(a.host.Own("follow a plugin that changed"), p.ID, !p.Enabled)
		go a.dropHomeNews(a.host.Own("follow a plugin that changed"), p.ID)
	}
	if p.ID == remotePlugin {
		go a.firstSteps.loadCompanion(a.host.Own("follow a plugin that changed"))
	}
}

func (a *app) busEvent(ctx context.Context, _ *pluginsdk.Host, sub string, ev pluginsdk.Event) {
	if a.graphs.Owns(sub) {
		a.graphs.BusEvent(ctx, sub, ev)
		return
	}
	switch ev.Topic {
	case "session.exited":
		a.signInExited(ctx, ev)
		a.setupChecks.setupFixExited(ev)
	case "ui.opened", "ui.idle", "ui.section", contract.TopicUIScreen:
		a.presenceEvent(ctx, ev)
	case terminalInstancesTopic:
		if workspaceID, ok := a.tools.apply(ev.Payload); ok {
			a.sweepOffers(ctx, workspaceID, true)
			a.kick(workspaceID)
		}
	case secretsapi.TopicReady, secretsapi.TopicChanged:
		if secretsapi.ForHooks(ev.Payload) {
			return
		}
		go a.envDrop.refreshStoredNames()
		go a.masks.Refresh(a.host, logError)
	case gitLandedTopic, returnedTopic, noticeTopic:
		a.news.Event(ev)
	case factoryapi.TopicReady, factoryapi.TopicRefsChanged:
		a.cardsEvent(ev)
	case pluginChangedTopic:
		a.cardsEvent(ev)
		a.pluginChanged(ev.Payload)
		a.editors.Handle(ev.Topic, ev.Payload)
	case memoryChangedTopic:
		if ev.Source == memorySource {
			a.memory.memoryChanged(ctx, ev.Payload)
		}
	case gitChangedTopic:
		var p gitChanged
		if json.Unmarshal(ev.Payload, &p) == nil {
			a.branches.Reset(p.Workspace)
			a.baseCache.reset(p.Workspace)
			a.folders.ResetOwners(p.Workspace)
			a.kick(p.Workspace)
			go a.checkQueues(p.Workspace)
		}
	case worktreeCreatedTopic:
		var t treeCreated
		if json.Unmarshal(ev.Payload, &t) == nil {
			a.folders.ResetOwners(t.Workspace)
			if t.Session != "" && t.Worktree != "" {
				go a.noteTree(t)
			}
		}
	case editorapi.TopicChanged:
		a.editors.Handle(ev.Topic, ev.Payload)
	case editorapi.TopicFile:
		var f editorapi.File
		if json.Unmarshal(ev.Payload, &f) == nil && a.setEditorFile(f) {
			logError("draw the chat beside a terminal", a.host.Invalidate(ctx, f.Workspace, routeBeside, nil))
		}
	case currentReviewTopic:
		var c editorapi.CurrentReview
		if json.Unmarshal(ev.Payload, &c) == nil && a.setCurrentReview(c) {
			a.kick(c.WorkspaceID)
			logError("draw the chat beside a terminal", a.host.Invalidate(ctx, c.WorkspaceID, routeBeside, nil))
		}
	case editorapi.TopicReview:
		if ws, people, ok := a.reviews.apply(ev.Payload); ok {
			a.reviewsChanged(ctx, ev.Seq, map[string][]string{ws: people})
		}
	case editorapi.TopicReady:
		a.reviewsChanged(ctx, ev.Seq, a.reviews.keepOnly(ev.Payload))
	case docsOpenedTopic, docsapi.TopicPresented, docsapi.TopicChanged:
		docEvent(ctx, ev, threadRedraw{a.host}, a.docPresented)
	case docsReadyTopic:
		a.settleAllGatedDocs()
	case contract.TopicPeopleChanged:
		followPeople(ev, a.host, questionPart(a), a.docThreads)
	case remoteChangedTopic:
		go a.firstSteps.loadCompanion(a.host.Own("follow the phone"))
	case contract.TopicRemoteWatching:
		var p contract.RemoteWatching
		if json.Unmarshal(ev.Payload, &p) == nil {
			a.kick(p.Workspace)
		}
	case contract.TopicWorkspaceCreated:
		var p contract.WorkspaceChanged
		if json.Unmarshal(ev.Payload, &p) == nil {
			a.kick(p.Workspace)
			go agentPages{a}.refreshRepos(p.Workspace)
			a.news.SpacesChanged()
		}
	case contract.TopicWorkspaceDeleted:
		var p contract.WorkspaceDeleted
		if json.Unmarshal(ev.Payload, &p) == nil {
			a.forgetWorkspace(p.Workspace)
			a.taskLookups.cards.Forget(p.Workspace)
			logError("refresh Inbox", a.host.Invalidate(ctx, "", routeInbox, nil))
			go forgetNews(a.news, p.Workspace)
			go a.grants.DropWorkspace(p.Workspace)
			go func() {
				// The threads tell their last word about their questions to people first.
				a.docThreads.ForgetWorkspace(a.host.Own("delete the questions about documents of a deleted workspace"), p.Workspace)
				a.questions.Forget(p.Workspace)
			}()
			for _, tracker := range sessionsTrackers(p.Workspace) {
				logError("forget sessions", a.sessionRevs.Forget(ctx, tracker))
			}
			go a.dropWorkspace(p.Workspace, nil, true)
		}
	case contract.TopicWorkspaceUpdated:
		var p contract.WorkspaceChanged
		if json.Unmarshal(ev.Payload, &p) == nil {
			a.kick(p.Workspace)
			go agentPages{a}.refreshRepos(p.Workspace)
			a.news.SpacesChanged()
			refreshNew(ctx, a.host, p.Workspace)
			logError("refresh Inbox", a.host.Invalidate(ctx, "", routeInbox, nil))
			go a.dropWorkspace(p.Workspace, a.worktreeGone, false)
			go a.offerRepos(p.Workspace)
			go a.cleanupOnSeen(p.Workspace)
		}
	}
}

func docEvent(ctx context.Context, ev pluginsdk.Event, threads threadRedraw, presented func(mode string, p docsapi.Presented)) {
	if ev.Topic == docsapi.TopicChanged {
		var p docsapi.Changed
		if json.Unmarshal(ev.Payload, &p) == nil {
			threads.changed(ctx, p.Workspace, p.Path)
		}
		return
	}
	var p docsapi.Presented
	if json.Unmarshal(ev.Payload, &p) == nil {
		presented(docModes[ev.Topic], p)
	}
}

func (a *app) busClosed(ctx context.Context, _ *pluginsdk.Host, sub string, err error) {
	if a.graphs.Owns(sub) {
		a.graphs.BusClosed(ctx, sub, err)
		return
	}
	fmt.Fprintf(os.Stderr, "agents: bus subscription %s closed: %v\n", sub, err)
}

func (a *app) addSession(rec record, loaded bool, ready *setup) *session {
	s, show := a.buildSession(rec, loaded, ready)
	show()
	return s
}

// buildSession makes a session that nobody can find and that tells no change before show.
func (a *app) buildSession(rec record, loaded bool, ready *setup) (_ *session, show func()) {
	var shown atomic.Bool
	var s *session
	s = newSession(rec, newEventLog(logPath(a.stateDir, rec.ID)), loaded, func(kind string, save bool) {
		if !shown.Load() {
			return
		}
		if kind == changeStream {
			a.kickStream(rec.Workspace, rec.ID)
			return
		}
		if kind == changeStatus {
			a.holdSynced(s)
			a.cardsSynced(s)
			if s.trustFlipped() {
				a.trustSynced(rec.Workspace)
			}
			a.wakeWaiters()
			a.statusChanged(s)
			threadRedraw{a.host}.authors(rec.Workspace)
			a.settleGatedDocs(s)
			questionPart(a).turned(s.snapshot())
			if child := s.snapshot(); child.RepoPath != "" && child.ParentSession != "" {
				go a.landingChanged()
			}
		}
		if snap := s.snapshot(); kind == changeStatus && snap.Status == statusClosed && !snap.AutoClosed {
			a.notes.superseded(rec.ID)
		}
		a.notes.mark(s, kind, save)
		a.kick(rec.Workspace)
		threadLook{a.docThreads}.changed(rec.ID)
	})
	s.masks, s.sent = &a.masks, transcript.NewSentImages(uploads(a.stateDir, rec.ID))
	s.leaked = func(surface string, names []string) { a.tellLeak(s, surface, names) }
	s.holdOf = heldCopies(rec)
	s.pauses = &a.pauses
	s.cards = rec.openCards()
	a.trustNeeds.seed(rec)
	s.trustOf = strings.Join(waitsForTrust(rec), ",")
	s.setup = ready
	s.wantTasks = func() { a.wantTasks(rec.Workspace, s) }
	s.turned = func(t agentsapi.Turn) {
		t.Finished = a.finished(t)
		a.notes.turn(s, t)
	}
	s.idled = func() { a.settleBackground(s) }
	if a.times != nil {
		s.timed = func() { a.times.ended(rec.ID) }
	}
	s.costed = func() {
		if !s.snapshot().isAside() {
			a.journalSession(s)
		}
	}
	s.holdCall = func(ctx context.Context, p *agentProc, request string, req harness.PermissionRequest) (harness.PermissionOutcome, bool) {
		return a.holdCall(ctx, s, p, request, req)
	}
	s.withdrawCall = func(request string) bool { return a.withdrawCall(s, request) }
	s.cycled = func() {
		s.mu.Lock()
		s.dropping++
		s.mu.Unlock()
		go func() {
			a.dropEnded(s)
			s.mu.Lock()
			s.dropping--
			owed := s.dropping == 0 && s.followOwed
			if owed {
				s.followOwed = false
				s.followedUpLocked()
			}
			s.mu.Unlock()
			a.cycleStarted(s)
			if owed {
				a.settleBackground(s)
			}
		}()
	}
	s.ran = func(c endedCall) { a.judgeCall(s, c) }
	s.slotted = func(c slotCall) { a.resources.CallEnded(rec.ID, c.call, c.task) }
	s.onProgress = func(p agentsapi.Progress) {
		ctx, cancel := context.WithTimeout(a.host.Own("publish the progress of a session"), callTimeout)
		defer cancel()
		if _, err := a.host.Publish(ctx, agentsapi.TopicProgress, p); err != nil {
			fmt.Fprintln(os.Stderr, "agents: publish progress:", err)
		}
		threadLook{a.docThreads}.changed(rec.ID)
	}
	s.queueEdit = func(c editedCall) {
		a.warnEdit(s, c)
		a.pushMemory(s, c)
	}
	s.memoryPush = func() bool { return len(a.memory.memoryPathRepos(rec.Workspace)) > 0 }
	s.toolsFree = func() { a.sendAfterTool(s) }
	s.steerCut = func(c steerCut) { a.tellSteerCut(s, c) }
	s.queuedLand = a.queues.live.Load
	var tree neighbours.TreeKey
	s.moved = func() { a.overlaps.Moved(tree.Of(s.snapshot().Worktree)) }
	s.toolGated = func() bool {
		last := a.lastGates.Load()
		return last == nil || len(toolGatedRepos(*last)) > 0
	}
	s.halting = a.stopping
	s.resolved = func(kind, request string) { a.notes.resolved(s, kind, request) }
	s.began = a.notes.superseded
	s.bounced = func() { a.steerText(s, askBounceText) }
	s.boardCard = func(el elicitation) bool {
		text := s.bounceBoardCard(el, a.askDeclined(s.snapshot()))
		if text != "" {
			a.steerText(s, text)
		}
		return text != ""
	}
	s.requested = func(kind, request string) {
		if kind == entryPermission {
			a.firstSteps.firstPermission(rec.ID, request)
		}
		a.notes.superseded(s.snapshot().ID)
		if kind == entryElicitation && a.askDeclined(s.snapshot()) == "" && s.cardChain() {
			a.steerText(s, askChainWarning)
		}
		switch {
		case kind == entryPermission:
			a.routePermissions(s)
		case kind != entryElicitation || !a.asksParent(s, s.snapshot()):
			a.notes.requested(s, kind, request)
		}
	}
	return s, func() {
		shown.Store(true)
		a.mu.Lock()
		a.sessions[rec.ID] = s
		a.mu.Unlock()
		recordsRev.Add(1)
	}
}

func (r *registry) session(id string) *session {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sessions[id]
}

func (r *registry) lookup(workspaceID, id string) (*session, error) {
	r.mu.Lock()
	s, ok := r.sessions[id]
	r.mu.Unlock()
	if !ok || s.snapshot().Workspace != workspaceID {
		return nil, fmt.Errorf("%w: %s", errNoSession, id)
	}
	return s, nil
}

func (a *app) presentRecord(rec *record) {
	rec.AsksParent = false
	if rec.Status == statusWaiting && rec.ParentSession != "" {
		if s := a.session(rec.ID); s != nil {
			rec.AsksParent = a.asksParent(s, *rec)
		}
	}
	if rec.Status == statusDone {
		*rec = a.reminders.present(*rec)
	}
}

func (r *record) presentsLive() bool {
	return r.AsksParent || r.Status == statusWaiting || r.Status == statusDone || len(r.UnreadDocs) > 0
}

func (a *app) refs(workspaceID string) []*record {
	out := a.roster.refs(a, workspaceID)
	for i, rec := range out {
		if !rec.presentsLive() {
			continue
		}
		own := *rec
		a.presentRecord(&own)
		a.dropGoneKept(&own)
		out[i] = &own
	}
	return out
}

func (a *app) list(workspaceID string) []record {
	return recordValues(a.refs(workspaceID))
}

func (a *app) listByWorkspace() map[string][]*record {
	workspaces := map[string]bool{}
	a.roster.each(a, func(rec *record) { workspaces[rec.Workspace] = true })
	out := map[string][]*record{}
	for id := range workspaces {
		if id != "" {
			out[id] = a.refs(id)
		}
	}
	return out
}

func (a *app) infos(workspaceID string, owner bool) []sessionInfo {
	recs := a.refs(workspaceID)
	skip := skipQuiet(recs, unitRoots(recs, recordsByID(recs)))
	skip.owner = owner
	return a.infosOf(workspaceID, recs, skip).infos
}

func (a *app) infosOf(workspaceID string, recs []*record, skip rowSkip) listRows {
	l := listRows{recs: recs, nests: nestsOf(recs), kids: kidsOf(recs), children: childStatuses(recs, a.gateRunOpen)}
	var needs []sessionInfo
	if !skip.guest {
		l.needs, needs = a.runNeeds.byRun(workspaceID), a.needRows(workspaceID, recs)
	}
	skip.keepAsking(recs, l.needs)
	tree := a.spendTree()
	owners := a.queueOwners(workspaceID, recs)
	built := slices.DeleteFunc(slices.Clone(recs), func(rec *record) bool { return skip.skips(rec.ID) })
	l.infos = make([]sessionInfo, 0, len(built)+len(needs))
	for _, shared := range built {
		rec := shared.forWire()
		discussion, cardTalk := shared.discussion(), shared.cardTalk()
		own := rec
		own.forReader(skip.owner, shared.HandoffAsk)
		info := baseInfo(&own, l.nests)
		info.AgentLabel, info.Can = agentLabel(rec.Agent), policyPart(a).can(rec, agent.Can(agentOf(rec)))
		info.AgentWords = rowAgentWords(rec)
		info.Discussion, info.CardDiscussion = discussion, cardTalk
		info.NotifyEffective, info.ChildStatus = a.effectiveNotify(rec), l.children[rec.ID]
		var live liveWaits
		if s := a.session(rec.ID); s != nil {
			live = s.liveWaits(rec)
			live.askedPeople = a.questions.Of(rec.ID)
			if started := s.turnStart().UTC(); rec.Status == statusRunning && !started.IsZero() {
				info.TurnStartedAt = &started
			}
		}
		fillWaiting(&info, live)
		if skip.owner {
			info = ownerRow(info, *shared)
		}
		if at, ok := a.reminders.at(rec.Workspace, rec.ID); ok && rec.Reminding {
			info.Activity, info.TurnStartedAt = &toolActivity{Title: reminderActivity(at), At: rec.UpdatedAt}, nil
		}
		if discussion != nil || cardTalk != nil {
			info.ModeLabel = discussWord
		}
		if info.ModeLabel == "" {
			info.ModeLabel = modeWord(rec.Agent, rec.Mode, nil)
		}
		info.ReviewProgress = a.reviews.shown(rec.ID, a.editors.State())
		if share := a.usage.SessionShare(tree.Of(rec.ID)); len(share) > 0 {
			info.LimitShare, info.ShareLabel, info.ShareWords, info.ShareDetail = share, shareLabel(share), shareWords(share), shareDetail(share)
		}
		info.Gate = a.gateState(*info.record)
		info.Landing = a.landing(*info.record)
		info.LandQueue = a.queues.placeOf(rec.ID)
		info.QueueOwner = owners[rec.ID]
		info.SlotWait, info.SlotHold = a.resources.View(rec.ID)
		info.SlotWaits = a.slotWaits(rec.ID, info.SlotWait)
		info.Ungated = a.ungated(*info.record)
		info.TurnHeld = a.turnHeld(*info.record)
		info.CallHeld = info.record.callHeld()
		info.Calls = a.callViews(*info.record)
		info.HeldRound = a.heldRound(*info.record)
		info.Aside = asideViewOf(rec)
		info.CanAside = a.canAside(rec)
		info.Suggestion = a.firstSteps.suggestionFor(rec)
		if rec.Status == statusError {
			failure := failureOf(rec)
			a.uiMu.Lock()
			needsAuth, cannotResume := a.recoveryLocked(rec)
			label := a.signInLabelLocked(rec)
			a.uiMu.Unlock()
			failure.Actions = labelSignIn(failureActions(rec.ID, needsAuth, cannotResume, rec.LimitWait.pausing()), label)
			info.Failure = &failure
		}
		if rec.closed() && rec.HandoffTo == "" && !rec.handingOff() && !gone(rec) {
			a.uiMu.Lock()
			_, cannotResume := a.recoveryLocked(rec)
			a.uiMu.Unlock()
			reopen := reopenAction(rec.ID, cannotResume, ownsTask(rec))
			info.Reopen = &reopen
		}
		a.handoffInfo(&info, *shared)
		if !rec.AskHoldUntil.IsZero() {
			info.AskHoldWord = askHoldWord
		}
		info.AskHeaderWord = askHeaderWord(*info.record)
		if rec.RepoPath != "" {
			info.Repo = filepath.Base(rec.RepoPath)
		}
		info.withTask(l.kids[rec.ID])
		if req := dockedBelow(rec, l.kids); req != "" {
			info.Requests = append(info.Requests, req)
		}
		l.infos = append(l.infos, info)
	}
	l.infos = append(l.infos, needs...)
	underCards(l.infos)
	setGroups(l.infos)
	seen := &a.inbox
	if skip.owner {
		seen = &a.ownerInbox
	}
	seen.apply(workspaceID, l.infos, !skip.guest)
	return l
}

func (a *app) needRows(workspaceID string, recs []*record) []sessionInfo {
	out := a.runRows(workspaceID, recs, func(info *sessionInfo, lander record) {
		if l := a.landing(lander); l != nil {
			info.GateRound = &gateRound{Round: l.Round, Label: fmt.Sprintf(reviewRoundLabel, l.Round), Verdict: gateStateReview}
			info.Title = info.GateRound.Label
		}
	})
	for _, n := range trustNeedsOf(recs) {
		n.Name, n.Point = a.trustGate(n.Gate)
		out = append(out, trustInfo(workspaceID, n))
	}
	return append(out, a.cardRows(workspaceID)...)
}

func baseInfo(rec *record, nest map[string]reviewerNest) sessionInfo {
	info := sessionInfo{record: rec, NeedsYou: needsYou(*rec), NoReply: noReplyWay(*rec), Service: rec.restricted(), ComposerDraft: rec.oldDraft()}
	if n, ok := nest[rec.ID]; ok {
		info.applyNest(n)
	}
	return info
}

func (a *app) runRows(workspaceID string, recs []*record, under func(*sessionInfo, record)) []sessionInfo {
	askers := a.gateAskers(recs)
	var out []sessionInfo
	for _, n := range a.runNeeds.list(workspaceID) {
		info := runInfo(workspaceID, n)
		if lander, ok := askers[n.Run]; ok {
			info.RowUnder, info.NestUnder = lander.ID, lander.ID
			if under != nil {
				under(&info, lander)
			}
		}
		out = append(out, info)
	}
	return out
}

func (i *sessionInfo) applyNest(n reviewerNest) {
	round := n.Round
	i.GateRound, i.Hidden = &round, !n.Shown
	if n.Tracked {
		i.NestUnder = n.Lander
	}
	if n.Shown && n.Open {
		i.RowUnder = n.Lander
	}
}

func decode(raw json.RawMessage, v any) error {
	return pluginsdk.DecodeArgs(raw, v)
}
