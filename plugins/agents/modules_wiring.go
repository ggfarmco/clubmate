package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/callpolicy"
	"clubmate/plugins/agents/internal/masking"
	"clubmate/plugins/agents/internal/neighbours"
	"clubmate/plugins/agents/internal/news"
	"clubmate/plugins/agents/internal/procgroups"
	"clubmate/plugins/agents/internal/repairs"
	"clubmate/plugins/agents/internal/selfrepo"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/docsapi"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/secretsapi"
)

// boot starts the plugin: each step in the order of init, with what a later step takes from an earlier one.
type boot struct {
	app     *app
	host    *pluginsdk.Host
	done    func(stage string)
	cut     map[*session]string // sessions that go on by themselves, with the text for the agent
	left    []*session          // sessions whose folder is gone
	making  []*session          // sessions whose worktree was not made yet
	readyAt int64
}

func (a *app) init(ctx context.Context, h *pluginsdk.Host) error {
	if err := procgroups.Check(); err != nil {
		return err
	}
	b := &boot{app: a, host: h, done: startStages(), cut: map[*session]string{}}
	for _, step := range []func(context.Context) error{b.modules, b.settings, b.stored, b.follow, b.queues} {
		if err := step(ctx); err != nil {
			return err
		}
	}
	b.loops()
	b.goOn(ctx)
	return nil
}

// modules makes the parts of the plugin and registers their routes and actions.
func (b *boot) modules(ctx context.Context) error {
	a, h := b.app, b.host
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
	b.delays()
	a.groups = procgroups.New(a.stateDir, termGrace)
	a.groups.Reap(orphanMarkers())
	a.self = selfrepo.New(a.stateDir)
	a.repairs = repairs.New(filepath.Join(a.stateDir, outcomesDirName), logError)
	a.graphs = a.newGraphs(h)
	agentPages{a}.register(h)
	a.wire()
	return nil
}

func (b *boot) delays() {
	a := b.app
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
	a.overlaps = neighbours.New(envDelay(touchedAgeEnv, neighbours.TouchedAge))
}

// settings reads what is not about one session: hooks, slots, limits, roles and the panels of the other plugins.
func (b *boot) settings(ctx context.Context) error {
	a, h := b.app, b.host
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
	a.callPolicies = &callpolicy.Policies{}
	for _, load := range []func(context.Context) error{quotasPart(a).load, rolesPart(a).load, loadRoute(a.stored)} {
		if err := load(ctx); err != nil {
			return err
		}
	}
	shows := func(section string) bool {
		return slices.ContainsFunc(sections, func(s sectionRef) bool { return s.ID == section })
	}
	a.wikiPanel, a.factoryPanel = shows(wikiSection), shows(factorySection)
	b.done("settings")
	return nil
}

// stored takes the sessions back from the store.
func (b *boot) stored(ctx context.Context) error {
	a, h := b.app, b.host
	if err := a.starts.Load(ctx, h, time.Now()); err != nil {
		return err
	}
	recs, err := loadRecords(ctx, h)
	if err != nil {
		return err
	}
	recs, orphans := apartHeirs(recs)
	go handovers{app: a}.drop(context.WithoutCancel(ctx), orphans)
	if err := a.questions.Load(ctx); err != nil {
		return err
	}
	b.done("session records")
	if err := a.firstSteps.firstRun.load(ctx, h, len(recs) > 0); err != nil {
		return err
	}
	for _, rec := range recs {
		b.restore(rec)
	}
	handovers{app: a}.resume(ctx, b.cut)
	tailsPart(a).resumeTails(ctx)
	a.sweepInputs()
	a.resources.Restore(ctx)
	go a.resources.Run(a.quit, a.trackHolderPIDs)
	go a.texts.Warm(a.logPaths(recs))
	go a.limitWait.watchLimitWaits()
	go a.seedGateRuns()
	go a.dropClosedGateTrees()
	go a.publishAllActivities(context.WithoutCancel(ctx))
	b.done("sessions")
	return nil
}

// stopped is what a stored session was in the middle of when the plugin stopped.
type stopped struct {
	stale    bool // its turn ran and nothing holds it
	waited   bool // the turn waited for the user
	byUser   bool // the user had stopped the turn, and the agent had not ended it yet
	gaveUp   bool
	oldDraft bool
	cleared  []clearedCall
	queue    []queuedPrompt
	spilled  bool
	owed     []agentsapi.Turn
}

// takeStopped takes from a stored record what the session itself keeps from now on, and ends the turn that the stop cut short.
func takeStopped(rec *record) stopped {
	if !busy(rec.Status) {
		rec.Held = nil
	}
	was := stopped{stale: busy(rec.Status) && rec.Held == nil, waited: rec.Status == statusWaiting}
	was.byUser = rec.takeStopping() && was.stale
	switch {
	case rec.Held != nil:
		rec.Status = statusRunning
	case was.byUser:
		rec.Status = statusDone
	case was.stale:
		rec.Status = statusIdle
	}
	was.cleared = rec.clearCalls()
	was.queue, was.spilled, was.owed = rec.Queue, rec.QueueSpilled, rec.TurnsOwed
	rec.Queue, rec.QueueSpilled, rec.TurnsOwed = nil, false, nil
	was.gaveUp = rec.Status == statusError && !rec.waitsToContinue() && rec.giveUp()
	was.oldDraft = rec.returnOldDraft(rec.UpdatedAt)
	return was
}

func (b *boot) restore(rec record) {
	a := b.app
	was := takeStopped(&rec)
	if rec.Held != nil {
		a.watchdog.heldAtStart(rec.ID)
	}
	var ready *setup
	if rec.Making != nil && !rec.closed() {
		ready = newSetup(*rec.Making)
	}
	s := a.addSession(rec, false, ready)
	if was.oldDraft || was.gaveUp {
		a.notes.mark(s, changeUpdate, true)
	}
	if ready != nil {
		b.making = append(b.making, s)
	}
	for _, t := range was.owed {
		s.owe(t)
		a.notes.turnOwed(s, t)
	}
	s.unmarkCalls(was.cleared)
	loaded := s.loadQueue(a.stateDir, was.queue, was.spilled)
	if was.byUser {
		s.mu.Lock()
		s.queue = withoutAuto(s.queue)
		s.mu.Unlock()
	}
	if loaded.settled {
		a.notes.mark(s, changeStatus, true)
	}
	asks := !rec.closed() && len(rec.HereCards) > 0 && a.restoreHere(s)
	if !rec.closed() && len(rec.HubAsks) > 0 && a.restoreAcross(s) {
		asks = true
	}
	if !rec.AskHoldUntil.IsZero() {
		a.askRearm(s)
	}
	if gone(rec) && !rec.closed() {
		b.left = append(b.left, s)
	}
	if !gone(rec) && (was.stale || asks) {
		a.notes.mark(s, changeStatus, true)
	}
	if text, ok := goesOn(rec, was, asks, loaded); ok {
		b.cut[s] = text
		cutTurn{s: s}.check(loaded.cut)
	} else if !rec.waitsToContinue() {
		end := docCut
		if was.byUser {
			end = docStopped
		}
		docPrompt{s: s}.end(end)
	}
}

// goesOn says that a session goes on by itself after the start, and with which text. A session that waits for an answer does not.
func goesOn(rec record, was stopped, asks bool, loaded loadedQueue) (text string, ok bool) {
	switch {
	case !was.stale:
		return "", loaded.waits && rec.durableStart() && rec.Turns == 0
	case gone(rec) || asks || was.byUser || rec.Night != "":
		return "", false
	case loaded.unsent:
		return "", true
	case was.waited:
		return cutOffText + askAgainText, true
	}
	return cutOffText, true
}

// topic is a subscription and the place in the bus from which it reads.
type topic struct {
	name  string
	after int64
}

func (b *boot) subscribe(ctx context.Context, topics ...topic) error {
	for _, t := range topics {
		if _, err := b.host.Subscribe(ctx, t.name, t.after); err != nil {
			return err
		}
	}
	return nil
}

// follow says that the plugin is ready and follows the core and the other plugins from there.
func (b *boot) follow(ctx context.Context) error {
	a, h := b.app, b.host
	ready, err := h.Publish(ctx, h.PluginID()+".ready", nil)
	if err != nil {
		return err
	}
	b.readyAt = ready.Seq
	if err := b.subscribe(ctx,
		topic{"workspace.*", ready.Seq},
		topic{"session.exited", ready.Seq},
		topic{"ui.*", ready.Seq},
		topic{gitChangedTopic, ready.Seq},
		topic{worktreeCreatedTopic, ready.Seq},
		topic{pluginChangedTopic, ready.Seq},
		topic{contract.TopicPeopleChanged, ready.Seq},
		topic{factoryapi.TopicReady + "," + factoryapi.TopicRefsChanged, ready.Seq},
		topic{editorapi.TopicFile + "," + editorapi.TopicChanged, ready.Seq},
		topic{currentReviewTopic, 0},
		topic{terminalInstancesTopic, 0},
		topic{secretsapi.TopicReady + "," + secretsapi.TopicChanged, ready.Seq},
	); err != nil {
		return err
	}
	go a.editors.Refresh(context.WithoutCancel(ctx))
	go a.envDrop.refreshStoredNames()
	go func() { logError("remove the Qwen caches", dropQwenCaches(a.stateDir)) }()
	time.AfterFunc(masking.Grace, a.masks.Settle)
	go a.masks.Refresh(a.host, logError)
	if err := b.subscribe(ctx, topic{memoryChangedTopic, ready.Seq}); err != nil {
		return err
	}
	go a.memory.refreshMemoryEngine(context.WithoutCancel(ctx))
	reviewsAfter, err := a.loadReviews(ctx, h)
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: load reviews:", err)
	}
	if err := b.subscribe(ctx, topic{editorapi.TopicReview + "," + editorapi.TopicReady, reviewsAfter}); err != nil {
		return err
	}
	if err := a.startNews(ctx, h, ready.Seq); err != nil {
		return err
	}
	return b.subscribe(ctx,
		topic{docsOpenedTopic, ready.Seq},
		topic{docsapi.TopicPresented, ready.Seq},
		topic{docsapi.TopicChanged, ready.Seq},
		topic{docsReadyTopic, ready.Seq},
		topic{remoteChangedTopic, ready.Seq},
		topic{contract.TopicRemoteWatching, ready.Seq},
	)
}

// queues takes the landing queues back. After it the plugin answers commands.
func (b *boot) queues(ctx context.Context) error {
	a := b.app
	if err := a.loadPresence(ctx); err != nil {
		return err
	}
	a.nightShift.reapNight(ctx)
	a.requeueLandPrompts()
	if err := a.restoreQueues(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "agents: restore landing queues:", err)
	}
	close(a.loaded)
	b.done("subscriptions and queues")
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
	return nil
}

func (b *boot) loops() {
	a := b.app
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
}

// goOn lets the sessions of before the stop go on, and draws the first screens.
func (b *boot) goOn(ctx context.Context) {
	a := b.app
	a.settleAllGatedDocs()
	for _, s := range b.making {
		a.makeStartWorktree(s)
	}
	go func() {
		a.closeGone(context.WithoutCancel(ctx), b.left)
		a.continueCutOff(b.cut)
		for _, s := range a.allSessions() {
			if _, goesOn := b.cut[s]; !goesOn && s.snapshot().HandoffNotes != "" {
				a.handoffAfter(s, false)
			}
		}
		questionPart(a).begin()
	}()
	go a.ensureSelf(context.WithoutCancel(ctx))
	go a.nightShift.nightLoop()
	b.done("setup")
	a.renderAll(ctx)
	b.done("first render")
	go a.firstSteps.loadCompanion(context.WithoutCancel(ctx))
	go a.startGraphs(ctx, b.readyAt)
}
