package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/secretsapi"
)

const (
	// handoffWorkLimit ends a slow look at the folder: the handoff goes on without it.
	handoffWorkLimit = 10 * time.Second
)

type handoffArgs struct {
	Session string `json:"session"`
	Note    string `json:"note"`
	Agent   string `json:"agent"`
	Model   string `json:"model"`
	Effort  string `json:"effort"`
	Request string `json:"request"`
	brief   string
}

func (h handoffArgs) chosen() bool {
	return h.Agent != "" || h.Model != "" || h.Effort != "" || h.Request != ""
}

type handoffResult struct {
	Session string `json:"session,omitempty"`
	Warning string `json:"warning,omitempty"`
	Asked   string `json:"asked,omitempty"`
	Text    string `json:"text,omitempty"`
}

// handover moves the work of a session to its heir. The steps are in docs/agents.md § Handoff. Each one after the intent may
// run again: a repeat, a retry and a start of the plugin all go through finish.
type handover struct {
	app *app
	old *session
	// next is the heir. It is in the list of sessions only after show.
	next *session
	show func()
	// ask is the request of an agent that the owner allowed. Only the handoff that still finds it may go on.
	ask string
	// warning is what the user should know of the agent that goes on.
	warning string
}

func (a *app) handoff(ctx context.Context, s *session, args handoffArgs, from string) (*session, error) {
	return (&handover{app: a, old: s}).begin(ctx, args, from)
}

func (h *handover) begin(ctx context.Context, args handoffArgs, from string) (*session, error) {
	if err := pluginsdk.NeedsKey(pluginsdk.AskedBy(ctx), doingHandoff); err != nil {
		return nil, err
	}
	rec := h.old.snapshot()
	again, err := handedAgain(rec, args)
	if err != nil {
		return nil, err
	}
	if again != handFirst {
		defer h.lock()()
		return h.again(ctx, args)
	}
	return h.first(ctx, rec, args, from)
}

// lock keeps the children, the landings and the repo requests of the session still while they move.
func (h *handover) lock() func() {
	a := h.app
	a.spawnMu.Lock()
	a.landMu.Lock()
	a.connectMu.Lock()
	return func() {
		a.connectMu.Unlock()
		a.landMu.Unlock()
		a.spawnMu.Unlock()
	}
}

func (h *handover) again(ctx context.Context, args handoffArgs) (*session, error) {
	again, err := handedAgain(h.old.snapshot(), args)
	switch {
	case err != nil:
		return nil, err
	case again == handDone:
		next := h.app.session(h.old.snapshot().HandoffTo)
		if next == nil {
			return nil, errHandedOff
		}
		return next, nil
	case again == handFinish:
		return h.resume(ctx)
	}
	return nil, errHandoffHeirGone
}

// first starts a handoff. rec is the session as begin saw it: a second read could find the same request on its way and refuse it.
func (h *handover) first(ctx context.Context, rec record, args handoffArgs, from string) (*session, error) {
	a, s := h.app, h.old
	if err := handoffRefused(rec); err != nil {
		return nil, err
	}
	to, err := h.receiver(ctx, rec, args)
	if err != nil {
		return nil, err
	}
	if err := h.signedIn(ctx, rec, to); err != nil {
		return nil, err
	}
	heirID := id.New(agentsapi.IDPrefix)
	request := cmp.Or(args.Request, heirID)
	var step string
	if args.brief == "" {
		if step, err = h.allowed(ctx, rec, to, request); err != nil {
			return h.unlessDone(ctx, args, err)
		}
		defer h.unmark(ctx, rec, request)
	}
	facts := handoffFacts{Note: args.Note, Step: step}
	if args.brief == "" {
		facts.Earlier, facts.Work = a.earlier(rec), workOf(ctx, rec.Worktree, func(ctx context.Context) string { return a.baseOf(ctx, rec) })
	}
	defer h.lock()()
	if again, err := handedAgain(s.snapshot(), args); err != nil || again != handFirst {
		return h.again(ctx, args)
	}
	old, _, _, subagents := s.handoffState()
	if err := handoffRefused(old); err != nil {
		return nil, err
	}
	if subagents > 0 {
		return nil, errHandoffSubagents
	}
	if err := a.canSpawnLocked(old.ParentSession); err != nil {
		return nil, err
	}
	if a.leavingLocked(old.Worktree) {
		return nil, errFolderLeaving
	}
	brief := promptArgs{Text: args.brief, From: from, By: pluginsdk.AskedBy(ctx)}
	if brief.Text == "" {
		facts.View = s.view(0)
		brief.Text = handoffBrief(facts)
	}
	heir := heirOf(old, cmp.Or(a.chainOf(old), old.ID), to)
	heir.ID = heirID
	ctx = context.WithoutCancel(ctx)
	ask := old.HandoffAsk
	if err := h.mark(ctx, heir.ID, request); err != nil {
		return nil, err
	}
	if err := h.store(ctx, heir, brief); err != nil {
		h.undo(ctx, heir, ask)
		return nil, fmt.Errorf("save the next session: %w", err)
	}
	err = h.finish(ctx)
	return h.next, err
}

// unlessDone gives the next session when the same request made it while this call asked the Factory.
func (h *handover) unlessDone(ctx context.Context, args handoffArgs, refused error) (*session, error) {
	defer h.lock()()
	if again, err := handedAgain(h.old.snapshot(), args); err != nil || again == handFirst {
		return nil, refused
	}
	return h.again(ctx, args)
}

// receiver picks the agent that goes on and checks what Clubmate knows of it. signedIn then asks the agent itself.
func (h *handover) receiver(ctx context.Context, rec record, args handoffArgs) (heirAgent, error) {
	a := h.app
	model, effort := h.old.picked()
	to, err := agentTo(rec, args, model, effort)
	if err != nil {
		return heirAgent{}, err
	}
	ag, ok := agent.Get(cmp.Or(to.ID, agentsapi.LegacyAgent))
	if !ok {
		return heirAgent{}, agent.Unknown(to.ID)
	}
	if a.knownOut(ag.ID()) {
		// Somebody can have signed in since. The new answer takes the place of the old one, and signedIn reports a failure.
		_ = h.signedIn(ctx, rec, to)
	}
	r := receiver{ID: ag.ID(), Label: ag.Label(), State: a.factsNow(ag.ID()).State(), Gated: a.toolGatesAllow(ctx, ag, rec.Worktree)}
	r = r.under(a.usage.Quotas(ag.ID()), a.usage.Account(ag.ID()), to.Model, time.Now())
	if h.warning, err = receives(r); err != nil {
		return heirAgent{}, err
	}
	if ag.ID() != agentOf(rec).ID() {
		to.Mode = agent.ModeWithin(ag, a.stored(ctx, modeStorageKey(ag.ID(), rec.Worktree)), agent.BreadthOf(agentOf(rec), rec.Mode))
	}
	return to, nil
}

// signedIn asks another agent for its account before anything changes: the old session would close and its wait for a limit would
// end while the next one can only wait for a sign-in. The same agent needs no question, since its next session waits as this one would.
func (h *handover) signedIn(ctx context.Context, rec record, to heirAgent) error {
	ag := agentByID(to.ID)
	if ag.ID() == agentOf(rec).ID() {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, signInAskLimit)
	defer cancel()
	in, err := h.app.asksSignIn(ctx, ag)
	switch {
	case err != nil:
		logError("ask "+ag.Label()+" for its sign-in", err)
		return fmt.Errorf("Clubmate could not check the sign-in of %s, so this session goes on. Start a session with %s to see what is wrong, or try again", ag.Label(), ag.Label())
	case !in:
		return errSignedOut(ag.Label())
	}
	return nil
}

// mark stores the intent. From here on the session starts no turn, and its new prompts wait for the heir.
func (h *handover) mark(ctx context.Context, heir, request string) error {
	s := h.old
	asked := s.askDocsWaiting()
	s.mu.Lock()
	ask := s.rec.HandoffAsk
	switch {
	case s.running || turnActive(s.rec):
		s.mu.Unlock()
		return errHandoffRunning
	case h.ask != "" && (ask == nil || ask.ID != h.ask):
		s.mu.Unlock()
		return errAskDecided
	}
	s.rec.handing(heir, request, asked)
	s.mu.Unlock()
	if err := h.app.notes.save(ctx, s); err != nil {
		h.release(ctx, ask)
		return fmt.Errorf("save the handoff: %w", err)
	}
	return nil
}

// store writes the heir while the old session is still open. It is not in the list of sessions yet, so nobody sees or starts it.
func (h *handover) store(ctx context.Context, heir record, brief promptArgs) error {
	now := time.Now().UTC()
	heir.Status, heir.CreatedAt, heir.UpdatedAt = statusIdle, now, now
	next, show := h.app.buildSession(heir, true, nil)
	h.next, h.show = next, show
	next.masks.Wait()
	surface := secretsapi.SurfaceTranscript
	if brief.From == "" {
		surface = secretsapi.SurfaceMessage
	}
	brief.ID = briefID(heir.ID)
	next.maskPrompt(&brief, surface)
	next.mu.Lock()
	next.enqueueLocked(brief)
	next.mu.Unlock()
	return h.app.notes.save(ctx, next)
}

// undo ends a handoff that has no heir: the old session goes on as if nobody had called.
func (h *handover) undo(ctx context.Context, heir record, ask *handoffAsk) {
	logError("drop the next session", h.dropHeir(ctx, heir))
	h.release(ctx, ask)
}

func (h *handover) dropHeir(ctx context.Context, heir record) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
	defer cancel()
	return errors.Join(h.app.host.StorageDelete(ctx, sessionStorageKey(heir)), newEventLog(logPath(h.app.stateDir, heir.ID)).Remove(), h.app.dropUploads(heir.ID))
}

// release takes the intent away. A session that is open goes on with its queue, and what a closed one still held is told as lost.
func (h *handover) release(ctx context.Context, ask *handoffAsk) {
	a, s := h.app, h.old
	s.mu.Lock()
	s.rec.handed(false)
	rec := s.rec
	var lost []queuedPrompt
	if rec.closed() {
		lost, s.queue = s.queue, nil
	} else if rec.HandoffAsk == nil {
		s.rec.HandoffAsk = ask
	}
	s.mu.Unlock()
	a.saveNow(ctx, s)
	a.questions.Kick()
	if !rec.closed() {
		logError("go on after a handoff", a.submit(s, nil))
		go func() {
			_, err := a.limitWait.continueDue(rec.Workspace)
			logError("go on after a limit", err)
		}()
		return
	}
	a.tellDropped(rec, fromAgents(lost), droppedClosed)
	a.questions.Lost(promptIDs(lost))
	logError("mark the test apps of "+rec.ID, testApps.Ended(rec.ID))
	if gone := s.endPluginAsks(); len(gone) > 0 {
		a.asksClosed(ctx, s, gone)
	}
	a.leaveQueues(ctx, rec.ID, "")
}

// resume goes on from the stored heir. With no heir the handoff never got far enough, so the old session goes on.
func (h *handover) resume(ctx context.Context) (*session, error) {
	a, s := h.app, h.old
	ctx = context.WithoutCancel(ctx)
	rec := s.snapshot()
	var stored savedRecord
	get, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	found, err := a.host.StorageGet(get, sessionStorageKey(record{ID: rec.Handing, Workspace: rec.Workspace}), &stored)
	if err != nil {
		h.stop()
		return nil, fmt.Errorf("read the next session: %w", err)
	}
	if !found || stored.ID != rec.Handing {
		h.release(ctx, nil)
		return nil, errHandoffHeirGone
	}
	heir := stored.current()
	queue, spilled := heir.Queue, heir.QueueSpilled
	heir.Queue, heir.QueueSpilled = nil, false
	h.next, h.show = a.buildSession(heir, false, nil)
	h.next.loadQueue(a.stateDir, queue, spilled)
	err = h.finish(ctx)
	return h.next, err
}

// stop leaves the intent, so the user or the next start of the plugin can finish the handoff. The old session stays closed.
func (h *handover) stop() {
	h.old.mu.Lock()
	h.old.rec.stuck = true
	h.old.mu.Unlock()
	h.old.changed(changeStatus, true)
}

func (h *handover) finish(ctx context.Context) error {
	h.close(ctx)
	left, err := h.pass(ctx)
	if err != nil {
		h.next = nil
		h.stop()
		return fmt.Errorf("finish the handoff: %w", err)
	}
	return h.start(ctx, left)
}

// close sends the answers that an ask doc still holds back, so they wait in the queue with the rest, and closes the old session.
func (h *handover) close(ctx context.Context) {
	a, s := h.app, h.old
	s.mu.Lock()
	s.loadLocked()
	request, held := s.askDocs.Held()
	s.mu.Unlock()
	if held {
		logError("send held answers", a.askRelease(s, request, "", nil))
	}
	if s.snapshot().closed() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	a.closeSession(ctx, s, false)
}

// leftover is what the old session had and the heir did not take.
type leftover struct {
	dropped []queuedPrompt
	wait    *limitWait
}

// pass copies the queue, the ask docs and the places in one write of the heir, and then names the heir in the old session. A
// prompt that comes between the two writes waits in the old queue, so it is copied before the old queue goes.
func (h *handover) pass(ctx context.Context) (leftover, error) {
	a, s, next := h.app, h.old, h.next
	heir := next.snapshot().ID
	for {
		s.mu.Lock()
		seen, unsure, old := s.unreadLocked(), s.rec.Unsure, s.rec
		s.mu.Unlock()
		p := passQueue(seen, unsure)
		p.DocSent = old.DocSent
		var err error
		if p.Queue, err = passUploads(a.stateDir, old.ID, heir, p.Queue); err != nil {
			return leftover{}, err
		}
		if p.Unsure, err = passUploads(a.stateDir, old.ID, heir, p.Unsure); err != nil {
			return leftover{}, err
		}
		docs := s.askDocsToMove(old.HandingAsks)
		var asked string
		if len(docs) > 0 {
			asked = askMovedText(docs)
		}
		next.takeAskDocs(docs)
		next.log.Flush()
		next.mu.Lock()
		next.queue = next.rec.take(addToBrief(next.queue, briefID(heir), asked, passedText(a.queues.all(), old.ID), p.Text), p, time.Now().UTC())
		next.mu.Unlock()
		if err := a.notes.save(ctx, next); err != nil {
			return leftover{}, err
		}
		left, linked, err := h.link(ctx, seen)
		if err != nil || linked {
			left.dropped = p.Dropped
			return left, err
		}
	}
}

// link is the write that ends the old session. When it fails, the session has its queue back and still waits for its heir.
func (h *handover) link(ctx context.Context, seen []queuedPrompt) (leftover, bool, error) {
	s, to := h.old, h.next.snapshot()
	s.mu.Lock()
	if hasNewer(s.queue, seen) {
		s.mu.Unlock()
		return leftover{}, false, nil
	}
	links, asks := s.rec.lineage, s.rec.HandingAsks
	work, tasks := s.rec.end(s.queue), s.rec.endTasks()
	s.rec.HandoffTo, s.rec.Chain, s.rec.HandingAsks = to.ID, to.Chain, nil
	s.queue, s.sending = nil, nil
	s.mu.Unlock()
	err := h.app.notes.save(ctx, s)
	if err == nil {
		return leftover{wait: work.wait}, true, nil
	}
	s.mu.Lock()
	s.rec.HandoffTo, s.rec.Chain, s.rec.HandingAsks = links.HandoffTo, links.Chain, asks
	s.queue = s.rec.reopen(work)
	s.rec.reopenTasks(tasks)
	s.mu.Unlock()
	return leftover{}, false, err
}

// start opens the heir and gives it what points at the old session.
func (h *handover) start(ctx context.Context, left leftover) error {
	a, s, next := h.app, h.old, h.next
	old := s.snapshot()
	h.show()
	a.limitWait.leaveLimitWait(old.Workspace, left.wait)
	h.point(ctx)
	a.tellDropped(old, fromAgents(left.dropped), droppedHanded)
	a.questions.Lost(promptIDs(left.dropped))
	next.mu.Lock()
	var brief string
	if len(next.queue) > 0 {
		brief = next.queue[0].Text
	}
	next.mu.Unlock()
	a.routeFirst(next, brief)
	a.announce(next, nil)
	next.changed(changeStatus, true)
	err := a.submit(next, nil)
	h.done(ctx)
	return err
}

// point moves what names the old session: each part may run twice.
func (h *handover) point(ctx context.Context) {
	a, s, next := h.app, h.old, h.next
	old, to := s.snapshot(), next.snapshot()
	a.moveAsks(ctx, s, next)
	a.questions.Handed(old.ID, to.ID)
	for _, kid := range a.children(old.ID) {
		kid.mu.Lock()
		kid.rec.ParentSession = to.ID
		kid.mu.Unlock()
		kid.changed(changeUpdate, true)
		a.saveNow(ctx, kid)
	}
	s.changed(changeStatus, true)
	logError("move the test apps of "+old.ID, testApps.Moved(old.ID, to.ID))
	h.publish(ctx, agentsapi.Successor{Workspace: old.Workspace, Old: old.ID, New: to.ID})
	a.giveWakes(to.ID, a.watchdog.endHandoff(old.ID, to.ID))
	a.kick(old.Workspace)
}

func (h *handover) publish(ctx context.Context, next agentsapi.Successor) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	_, err := h.app.host.Publish(ctx, agentsapi.TopicSuccessor, next)
	logError("publish "+agentsapi.TopicSuccessor, err)
}

// done gives the heir its places after its first turn began, so the turn of a landing is a prompt of its own.
func (h *handover) done(ctx context.Context) {
	rec := h.old.snapshot()
	h.app.leaveQueues(ctx, rec.ID, rec.HandoffTo)
	h.old.mu.Lock()
	h.old.rec.handed(true)
	h.old.mu.Unlock()
	h.app.saveNow(ctx, h.old)
	h.app.questions.Kick()
}

// handovers finishes at the start of the plugin what a stop cut short.
type handovers struct {
	app *app
}

// resume takes the sessions of a handoff out of cut, since only the heir goes on. The work waits until the plugin is ready.
func (h handovers) resume(ctx context.Context, cut map[*session]string) {
	var left []*handover
	for _, s := range h.app.allSessions() {
		rec := s.snapshot()
		if rec.Handing == "" {
			continue
		}
		left = append(left, &handover{app: h.app, old: s})
		delete(cut, s)
		cutTurn{s: s}.drop()
		if next := h.app.session(rec.HandoffTo); next != nil {
			if _, ok := cut[next]; !ok {
				cut[next] = ""
			}
		}
	}
	if len(left) == 0 {
		return
	}
	go func() {
		select {
		case <-h.app.loaded:
		case <-h.app.quit:
			return
		}
		for _, one := range left {
			one.repair(h.app.host.Own("finish a handoff after a start"))
		}
	}()
}

func (h *handover) repair(ctx context.Context) {
	defer h.lock()()
	rec := h.old.snapshot()
	switch {
	case rec.Handing == "":
	case rec.HandoffTo == "":
		if _, err := h.resume(ctx); err != nil {
			logError("finish the handoff of "+rec.ID, err)
		}
	default:
		if h.next = h.app.session(rec.HandoffTo); h.next != nil {
			h.point(ctx)
		}
		h.done(ctx)
	}
}

// drop deletes the sessions of handoffs that never began.
func (h handovers) drop(ctx context.Context, orphans []record) {
	for _, rec := range orphans {
		logError("drop a session that no handoff waits for", (&handover{app: h.app}).dropHeir(ctx, rec))
	}
}

// earlier are the transcripts of the chain before this session, oldest first.
func (r *registry) earlier(rec record) []transcriptView {
	var out []transcriptView
	seen := map[string]bool{rec.ID: true}
	for prev := r.session(rec.HandoffFrom); prev != nil && len(out) < continuedHops; prev = r.session(prev.snapshot().HandoffFrom) {
		id := prev.snapshot().ID
		if seen[id] {
			break
		}
		seen[id] = true
		out = append(out, prev.view(0))
	}
	slices.Reverse(out)
	return out
}

// workOf reads the branch and the changed files for the next session. An empty base is the default branch. It runs git, so no lock is held here.
func workOf(ctx context.Context, worktree string, baseOf func(ctx context.Context) string) handoffWork {
	ctx, cancel := context.WithTimeout(ctx, handoffWorkLimit)
	defer cancel()
	w := handoffWork{Branch: gitrepo.BranchAt(ctx, worktree)}
	if w.Branch == "" {
		return w
	}
	open, err := gitrepo.TouchedFiles(ctx, worktree, "HEAD")
	if err != nil {
		logError("read the open files for a handoff", err)
		w.Failed = true
		return w
	}
	w.Open, w.Changed = open.Files, open.Files
	base := baseOf(ctx)
	if base == "" {
		if base, err = localDefault(ctx, worktree); err != nil {
			return w
		}
	}
	if base == w.Branch {
		return w
	}
	all, err := gitrepo.TouchedFiles(ctx, worktree, base)
	if err != nil {
		logError("read the changed files for a handoff", err)
		w.Failed = true
		return w
	}
	w.Base, w.Changed = base, all.Files
	return w
}

func clipRunes(text string, limit int) string {
	r := []rune(text)
	if len(r) <= limit {
		return text
	}
	return string(r[:limit]) + "…"
}
