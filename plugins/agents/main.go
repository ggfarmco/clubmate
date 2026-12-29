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
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/graphs"
	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/agents/internal/hub"
	"clubmate/plugins/agents/internal/imaging"
	"clubmate/plugins/agents/internal/limits"
	"clubmate/plugins/agents/internal/masking"
	"clubmate/plugins/agents/internal/news"
	"clubmate/plugins/agents/internal/procgroups"
	"clubmate/plugins/agents/internal/repairs"
	"clubmate/plugins/agents/internal/repocache"
	"clubmate/plugins/agents/internal/resources"
	"clubmate/plugins/agents/internal/selfrepo"
	"clubmate/plugins/agents/internal/starts"
	"clubmate/plugins/agents/internal/textsearch"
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
	handoffAt    atomic.Int64
	notes        *notifier
	groups       *procgroups.Groups
	codePanel    bool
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
	overlapCache overlapCache
	roster       roster
	testSlots    testSlots
	reviews      *reviewBoard
	self         *selfrepo.Store
	news         *newsWire
	repairs      *repairs.Store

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
	classify       func(ctx context.Context, prompt string) (string, error)
	gateRuns       sync.Map
	docsRun        func(ctx context.Context, id, workspaceID string, args map[string]any) error
	screenRead     func(ctx context.Context, workspaceID string) (contract.UIScreen, error)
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
	a := &app{loaded: make(chan struct{}), quit: make(chan struct{}), openWake: make(chan struct{}, 1), watchdog: newWatchdog(), reviews: newReviewBoard(), registry: newRegistry(), uiState: newUIState()}
	a.classify = a.setupChecks.classify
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

func (a *app) init(ctx context.Context, h *pluginsdk.Host) error {
	if err := procgroups.Check(); err != nil {
		return err
	}
	done := startStages()
	a.masks.Open()
	a.host, a.taskLookups.cards.Host = h, h
	addRoutes(h, a)
	a.sessionRevs.Store = h
	a.stateDir = pluginsdk.StateDir()
	if a.stateDir == "" {
		return errNoStateDir
	}
	a.secureOutcomes()
	stored, err := news.Load(ctx, h, time.Now)
	if err != nil {
		return err
	}
	a.news = news.NewWire[record](stored)
	a.times = newTimesKeeper(a)
	a.notes = newNotifier(h, a.stateDir)
	a.notes.news = a.news
	a.notes.above = a.ancestors
	a.notes.saved = func(s *session) {
		a.makeStartWorktree(s)
		s.changed(changeStatus, false)
		logError("send the first prompt", a.submit(s, nil))
	}
	a.catalog = newCatalog(a.stateDir)
	a.sendHold = envDelay(sendHoldEnv, 0)
	a.attachHold = envDelay(attachHoldEnv, 0)
	a.rechecks = recheckDelays(envDelay(recheckEnv, 0))
	a.trustPoll = envDelay(trustPollEnv, trustPollDefault)
	a.takeHold = envDelay(takeHoldEnv, 0)
	askHold = askHoldFromEnv()
	a.closeGate = os.Getenv(closeGateEnv)
	a.roundAfter = envDelay(roundResetEnv, roundReset)
	a.olderAfter = envDelay(olderAfterEnv, olderAfter)
	a.permHold = envDelay(permHoldEnv, permHold)
	a.groups = procgroups.New(a.stateDir, termGrace)
	a.groups.Reap(orphanMarkers())
	a.self = selfrepo.New(a.stateDir)
	a.repairs = repairs.New(filepath.Join(a.stateDir, outcomesDirName), logError)
	a.graphs = a.newGraphs(h)
	agentPages{a}.register(h)
	a.wire()
	installHooks(a.stateDir)
	a.loadSlots(ctx)
	a.loadCloseAfter(ctx)
	a.loadHandoffLimit(ctx)
	a.memory.loadMemoryEngine(ctx)
	logError("write the tool hooks", a.syncToolHooks(ctx))
	a.sweepToolHooks(time.Now())
	go a.hookLoop(envDelay(toolHookPollEnv, toolHookPoll))
	var sections []sectionRef
	if err := h.Call(ctx, "ui.sections", nil, &sections); err != nil {
		return err
	}
	a.usage.OnShare, a.usage.Tree = a.sharesChanged, a.spendTree
	if err := a.usage.Load(ctx, h); err != nil {
		return err
	}
	a.codePanel = slices.ContainsFunc(sections, func(s sectionRef) bool { return s.ID == editorSection })
	logError("editor state", a.editors.Load(ctx))
	a.wikiPanel = slices.ContainsFunc(sections, func(s sectionRef) bool { return s.ID == wikiSection })
	a.factoryPanel = slices.ContainsFunc(sections, func(s sectionRef) bool { return s.ID == factorySection })
	done("settings")
	if err := a.starts.Load(ctx, h, time.Now()); err != nil {
		return err
	}
	recs, err := loadRecords(ctx, h)
	if err != nil {
		return err
	}
	if err := a.questions.Load(ctx); err != nil {
		return err
	}
	done("session records")
	if err := a.firstSteps.firstRun.load(ctx, h, len(recs) > 0); err != nil {
		return err
	}
	cut := map[*session]string{}
	var left, making []*session
	for _, rec := range recs {
		if !busy(rec.Status) {
			rec.Held = nil
		}
		stale := busy(rec.Status) && rec.Held == nil
		stopped := rec.takeStopping() && stale
		switch {
		case stopped:
			rec.Status = statusDone
		case stale:
			rec.Status = statusIdle
		}
		if rec.Held != nil {
			rec.Status = statusRunning
			a.watchdog.heldAtStart(rec.ID)
		}
		cleared := rec.clearCalls()
		queue, spilled := rec.Queue, rec.QueueSpilled
		rec.Queue, rec.QueueSpilled = nil, false
		owed := rec.TurnsOwed
		rec.TurnsOwed = nil
		gaveUp := rec.Status == statusError && !rec.waitsToContinue() && rec.giveUp()
		var ready *setup
		if rec.Making != nil && !rec.closed() {
			ready = newSetup(*rec.Making)
		}
		oldDraft := rec.returnOldDraft(rec.UpdatedAt)
		s := a.addSession(rec, false, ready)
		if oldDraft {
			a.notes.mark(s, changeUpdate, true)
		}
		if ready != nil {
			making = append(making, s)
		}
		if gaveUp {
			a.notes.mark(s, changeUpdate, true)
		}
		for _, t := range owed {
			s.owe(t)
			a.notes.turnOwed(s, t)
		}
		s.unmarkCalls(cleared)
		unsent := false
		if !rec.closed() {
			if spilled {
				if queue, err = readSpilledQueue(a.stateDir, rec.ID); err != nil {
					fmt.Fprintln(os.Stderr, "agents: read spilled queue:", err)
				}
			}
			stored := slices.Clone(queue)
			queue, unsent = restoredQueue(a.stateDir, rec.ID, queue)
			s.restoreQueue(queue)
			if stopped {
				s.mu.Lock()
				s.queue = withoutAuto(s.queue)
				s.mu.Unlock()
			}
			queue = s.queued()
			if rec.durableStart() && rec.Turns == 0 && !stale && len(queue) > 0 {
				cut[s] = ""
			}
			if s.settleDelivered(stored, queue) {
				a.notes.mark(s, changeStatus, true)
			}
		}
		waitsAlone := !rec.closed() && len(rec.HereCards) > 0 && a.restoreHere(s)
		if !rec.closed() && len(rec.HubAsks) > 0 && a.restoreAcross(s) {
			waitsAlone = true
		}
		if !rec.AskHoldUntil.IsZero() {
			a.askRearm(s)
		}
		if gone(rec) {
			if !rec.closed() {
				left = append(left, s)
			}
			continue
		}
		if stale || waitsAlone {
			a.notes.mark(s, changeStatus, true)
			if rec.Night == "" && !waitsAlone && !stopped {
				cut[s] = cutOffText
				if unsent {
					cut[s] = ""
				}
			}
		}
	}
	a.repairHandoffs(ctx, cut)
	a.sweepInputs()
	a.resources.Restore(ctx)
	go a.resources.Run(a.quit, a.trackHolderPIDs)
	go a.texts.Warm(a.logPaths(recs))
	go a.limitWait.watchLimitWaits()
	go a.seedGateRuns()
	go a.dropClosedGateTrees()
	go a.publishAllActivities(context.WithoutCancel(ctx))
	done("sessions")
	ready, err := h.Publish(ctx, h.PluginID()+".ready", nil)
	if err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, "workspace.*", ready.Seq); err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, "session.exited", ready.Seq); err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, "ui.*", ready.Seq); err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, gitChangedTopic, ready.Seq); err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, worktreeCreatedTopic, ready.Seq); err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, pluginChangedTopic, ready.Seq); err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, contract.TopicPeopleChanged, ready.Seq); err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, factoryapi.TopicReady+","+factoryapi.TopicRefsChanged, ready.Seq); err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, editorapi.TopicFile+","+editorapi.TopicChanged, ready.Seq); err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, currentReviewTopic, 0); err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, nvimInstancesTopic+","+terminalInstancesTopic, 0); err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, secretsapi.TopicReady+","+secretsapi.TopicChanged, ready.Seq); err != nil {
		return err
	}
	go a.editors.Refresh(context.WithoutCancel(ctx))
	go a.envDrop.refreshStoredNames()
	go func() { logError("remove the Qwen caches", dropQwenCaches(a.stateDir)) }()
	time.AfterFunc(masking.Grace, a.masks.Settle)
	go a.masks.Refresh(a.host, logError)
	if _, err := h.Subscribe(ctx, memoryChangedTopic, ready.Seq); err != nil {
		return err
	}
	go a.memory.refreshMemoryEngine(context.WithoutCancel(ctx))
	reviewsAfter, err := a.loadReviews(ctx, h)
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: load reviews:", err)
	}
	if _, err := h.Subscribe(ctx, editorapi.TopicReview+","+editorapi.TopicReady, reviewsAfter); err != nil {
		return err
	}
	if err := a.startNews(ctx, h, ready.Seq); err != nil {
		return err
	}
	for _, topic := range []string{docsOpenedTopic, docsapi.TopicPresented, docsReadyTopic} {
		if _, err := h.Subscribe(ctx, topic, ready.Seq); err != nil {
			return err
		}
	}
	watched, err := h.WatchedSections(ctx, ready.Seq)
	if err != nil {
		return err
	}
	for id, sections := range watched {
		a.setWatched(id, sections)
	}
	if _, err := h.Subscribe(ctx, remoteChangedTopic, ready.Seq); err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, contract.TopicRemoteWatching, ready.Seq); err != nil {
		return err
	}
	if err := a.loadPresence(ctx); err != nil {
		return err
	}
	a.nightShift.reapNight(ctx)
	a.requeueLandPrompts()
	if err := a.restoreQueues(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "agents: restore landing queues:", err)
	}
	close(a.loaded)
	done("subscriptions and queues")
	if err := a.setupChecks.loadSetupFixes(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "agents: load setup fixes:", err)
	}
	a.setupChecks.loadInstallFailures()
	a.setupChecks.recheckSetup()
	go a.setupChecks.login.Run(a.quit, envDelay(loginEnv, loginEvery))
	a.resumeClones()
	go a.landingAtStart()
	go a.readAsksAgain()
	a.refreshSettings(ctx)
	go a.suspendIdleLoop(envDelay(suspendAfterEnv, suspendAfter))
	go a.closeDoneLoop()
	go a.times.run()
	go a.deleteOldLoop(envDelay(deleteAfterEnv, deleteAfter))
	go func() { // up to 0.9 the plugin kept there which chats a Mac showed; now each client keeps it
		logError("forget the shown sessions", a.host.StorageDeletePrefix(a.host.Own("drop an old key after a start"), "shownSessions/"))
	}()
	go a.pruneVerdictsLoop(envDelay(verdictKeepEnv, verdictKeep))
	go a.prCheckLoop(envDelay(prCheckEnv, prCheckEvery))
	go a.landQueueLoop(envDelay(queueLoopEnv, queueLoopEvery))
	go a.ageOpenLoop(envDelay(openAfterEnv, openAfter))
	go a.roundResetLoop(a.roundAfter)
	a.settleAllGatedDocs()
	for _, s := range making {
		a.makeStartWorktree(s)
	}
	go func() {
		a.closeGone(context.WithoutCancel(ctx), left)
		a.continueCutOff(cut)
		for _, s := range a.allSessions() {
			if _, goesOn := cut[s]; !goesOn && s.snapshot().HandoffNotes != "" {
				a.handoffAfter(s, false)
			}
		}
		questionPart(a).begin()
	}()
	go a.ensureSelf(context.WithoutCancel(ctx))
	go a.nightShift.nightLoop()
	done("setup")
	a.renderAll(ctx)
	done("first render")
	go a.firstSteps.loadCompanion(context.WithoutCancel(ctx))
	go a.startGraphs(ctx, ready.Seq)
	return nil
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
	case nvimInstancesTopic, terminalInstancesTopic:
		if workspaceID, ok := a.tools.apply(ev.Topic, ev.Payload); ok {
			if ev.Topic == terminalInstancesTopic {
				a.sweepOffers(ctx, workspaceID, true)
			}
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
			a.kick(f.Workspace)
		}
	case currentReviewTopic:
		var c editorapi.CurrentReview
		if json.Unmarshal(ev.Payload, &c) == nil && a.setCurrentReview(c) {
			a.kick(c.WorkspaceID)
		}
	case editorapi.TopicReview:
		if ws, people, ok := a.reviews.apply(ev.Payload); ok {
			a.reviewsChanged(ctx, ev.Seq, map[string][]string{ws: people})
		}
	case editorapi.TopicReady:
		a.reviewsChanged(ctx, ev.Seq, a.reviews.keepOnly(ev.Payload))
	case docsOpenedTopic, docsapi.TopicPresented:
		var p docsapi.Presented
		if json.Unmarshal(ev.Payload, &p) == nil {
			a.docPresented(docModes[ev.Topic], p)
		}
	case docsReadyTopic:
		a.settleAllGatedDocs()
	case contract.TopicPeopleChanged:
		questionPart(a).peopleChanged(ev)
	case remoteChangedTopic:
		go a.firstSteps.loadCompanion(a.host.Own("follow the phone"))
	case contract.TopicRemoteWatching:
		var p contract.RemoteWatching
		if json.Unmarshal(ev.Payload, &p) == nil {
			a.setWatched(p.Workspace, p.Sections)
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
			go a.questions.Forget(p.Workspace)
			for _, guest := range []bool{false, true} {
				logError("forget sessions", a.sessionRevs.Forget(ctx, sessionsTracker(p.Workspace, guest)))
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

func (a *app) busClosed(ctx context.Context, _ *pluginsdk.Host, sub string, err error) {
	if a.graphs.Owns(sub) {
		a.graphs.BusClosed(ctx, sub, err)
		return
	}
	fmt.Fprintf(os.Stderr, "agents: bus subscription %s closed: %v\n", sub, err)
}

func (a *app) addSession(rec record, loaded bool, ready *setup) *session {
	var s *session
	s = newSession(rec, newEventLog(logPath(a.stateDir, rec.ID)), loaded, func(kind string, save bool) {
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
	})
	s.masks = &a.masks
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
	s.holdCall = func(ctx context.Context, p *agentProc, request string, req acp.RequestPermissionRequest) (acp.PermissionOutcome, bool) {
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
	}
	s.queueEdit = func(c editedCall) {
		a.warnEdit(s, c)
		a.pushMemory(s, c)
	}
	s.memoryPush = func() bool { return len(a.memory.memoryPathRepos(rec.Workspace)) > 0 }
	s.toolsFree = func() { a.sendAfterTool(s) }
	s.steerCut = func(c steerCut) { a.tellSteerCut(s, c) }
	s.queuedLand = a.queues.live.Load
	var tree treeKeyCache
	s.moved = func() { a.overlapCache.move(tree.of(s.snapshot().Worktree)) }
	s.toolGated = func() bool {
		last := a.lastGates.Load()
		return last == nil || len(toolGatedRepos(*last)) > 0
	}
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
	a.mu.Lock()
	a.sessions[rec.ID] = s
	a.mu.Unlock()
	recordsRev.Add(1)
	return s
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

func (a *app) infos(workspaceID string) []sessionInfo {
	recs := a.refs(workspaceID)
	return a.infosOf(workspaceID, recs, skipQuiet(recs, unitRoots(recs, recordsByID(recs)))).infos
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
		info := baseInfo(&own, l.nests)
		info.AgentLabel, info.Can = agentLabel(rec.Agent), agent.Can(agentOf(rec))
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
		a.handoffInfo(&info, rec)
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
	a.inbox.apply(workspaceID, l.infos, !skip.guest)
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
	info := sessionInfo{record: rec, NeedsYou: needsYou(*rec), Service: rec.restricted(), ComposerDraft: rec.oldDraft()}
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
