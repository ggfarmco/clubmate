package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/files"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/askdoc"
	"clubmate/plugins/agents/internal/runtime"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/landgate"
	"clubmate/plugins/internal/secretsapi"
)

const (
	checktimeCmd  = cmdid.EditorsReload
	embedLimit    = 1 << 20
	imageOmitted  = "[An image was attached, but this agent does not accept images.]"
	retryDelay    = 3 * time.Second
	bindAttempts  = 3
	sendHoldEnv   = "CLUBMATE_AGENTS_SEND_HOLD"
	attachHoldEnv = "CLUBMATE_AGENTS_ATTACH_HOLD"
	stopWaitEnv   = "CLUBMATE_AGENTS_STOP_WAIT"
	stopWait      = 10 * time.Second
	stopPoll      = time.Second
	stopNotice    = "Stopping. The agent has not confirmed it yet."
	takeHoldEnv   = "CLUBMATE_AGENTS_TAKE_HOLD"
	retryNotice   = "The turn failed; retrying once"
	notSentGone   = "Not sent: the worktree was removed"
	goneNotice    = "The worktree was removed"
	retryFormat   = "[Clubmate] Your previous reply ended with an error (%s). Continue the task from where you stopped."
	fromFormat    = "[From Clubmate agent session \"%s\" (%s), not from the user]\n\n"
	fromUnknown   = "[From another agent session, not from the user]\n\n"
)

type runState struct {
	proc            *agentProc
	running         bool
	cycle           bool
	cycleAuth       string
	background      map[string]bool
	cancelRequested bool
	prior           string
	started         time.Time
	perms           map[string]*pendingPermission
	calls           []*heldCall
	refusals        []callRefusal
	owed            []owedFindings
	gateMsgs        map[string]gateMessage
	telling         map[string]bool
	userOnly        map[string]bool
	secrets         map[string]*secretAsk
	queue           []queuedPrompt
	sending         *queuedPrompt
	epoch           int
	superseded      map[string]bool
	asked           bool
	ending          *turnOutcome
	answered        bool
	late            bool
	refused         string
	noted           bool
}

func (a *app) prompt(ctx context.Context, workspaceID string, args promptArgs) error {
	s, err := a.lookup(workspaceID, args.Session)
	if err != nil {
		return err
	}
	if err := args.sign(ctx); err != nil {
		return err
	}
	if s.snapshot().applied(args.ID) {
		return a.notes.save(ctx, s)
	}
	if args.question != "" && !s.takesQuestion(args.question) {
		return errQuestionAnswered
	}
	if s.worktreeGone() {
		return errWorktreeRemoved
	}
	if err := a.saveUploads(s.snapshot().ID, args.Attachments); err != nil {
		return err
	}
	if err := a.refuseLeaving(s.snapshot().Worktree); err != nil {
		return err
	}
	if args.question != "" {
		return a.answerAsked(s, args)
	}
	s.maskPrompt(&args, promptSurface(args))
	a.askIntercept(s, &args)
	if args.From == "" {
		a.routeFirst(s, args.Text)
		return a.submit(s, &args)
	}
	if s.snapshot().ParentSession != args.From {
		return a.submit(s, &args)
	}
	a.spawnMu.Lock()
	defer a.spawnMu.Unlock()
	if st := s.snapshot().Status; st != statusRunning && st != statusWaiting && a.limitChildren(args.From) >= maxChildren {
		return errChildLimit
	}
	return a.submit(s, &args)
}

// submit stores the prompt before it picks a way, so a stop at any moment after the reply neither loses it nor sends it twice.
func (a *app) submit(s *session, args *promptArgs) error {
	s.masks.Wait()
	if args == nil {
		return a.submitQueued(s)
	}
	s.maskPrompt(args, promptSurface(*args))
	if args.User {
		a.resetRounds(s, time.Time{})
	}
	unlock, err := a.lockAsideParent(s)
	if err != nil {
		return err
	}
	s.mu.Lock()
	unlock()
	s.loadLocked()
	switch {
	case s.rec.closed() && !s.rec.handingOff():
		s.mu.Unlock()
		return errClosed
	case s.rec.applied(args.ID):
		s.mu.Unlock()
		return a.notes.save(a.host.Own("save the queue of a session"), s)
	}
	s.enqueueLocked(*args)
	q := &s.queue[len(s.queue)-1]
	id := q.ID
	way := wayOf(sendFacts{Running: s.running, Steers: s.steersLocked(), OpenTool: len(s.openCallsLocked()) > 0, Queued: args.Queued, Told: args.From != "" || args.User})
	if args.Doc != "" {
		way = docWayOf(way, args.Queued)
	}
	q.AfterTool, q.Steering = way == sendAfterCall, way == sendSteer
	if way != sendTurn {
		s.mu.Unlock()
	} else if a.runQueuedLocked(s) {
		return nil
	}
	if err := a.notes.save(a.host.Own("save the queue of a session"), s); err != nil {
		if args.ID != "" {
			s.mu.Lock()
			s.queue = slices.DeleteFunc(s.queue, func(q queuedPrompt) bool { return q.ID == id })
			s.rec.forget(args.ID)
			s.steerAnsweredLocked()
			s.mu.Unlock()
			return err
		}
		logError("save the prompt", err)
	}
	s.changed(changeUpdate, true)
	a.wakeWaiters()
	if args.Doc != "" && way == sendAfterCall {
		go a.sendAfterTool(s)
	}
	if way == sendSteer && !a.steerQueued(s, id) {
		return a.submitQueued(s)
	}
	return nil
}

func (a *app) submitQueued(s *session) error {
	unlock, err := a.lockAsideParent(s)
	if err != nil {
		return err
	}
	s.mu.Lock()
	unlock()
	s.loadLocked()
	switch {
	case s.rec.closed():
		s.mu.Unlock()
		return errClosed
	case s.running:
		s.mu.Unlock()
		return nil
	}
	a.runQueuedLocked(s)
	return nil
}

func (a *app) answerAsked(s *session, args promptArgs) error {
	s.masks.Wait()
	s.maskPrompt(&args, promptSurface(args))
	unlock, err := a.lockAsideParent(s)
	if err != nil {
		return err
	}
	s.mu.Lock()
	unlock()
	s.loadLocked()
	if err := s.takesAnswerLocked(args.question); err != nil {
		s.mu.Unlock()
		return err
	}
	if lead, ok := s.askTakeRejectLocked(args.Text); ok {
		args.Lead = lead
	}
	dropped := s.resetRoundsLocked(time.Time{})
	s.queue, _ = s.rec.holdUnkeyed(s.queue)
	s.enqueueLocked(args)
	s.queue = beforeDocs(s.queue)
	next, ok := s.dequeueLocked()
	if !ok {
		s.mu.Unlock()
		a.roundsDropped(dropped)
		return errQuestionBusy
	}
	turn, epoch := s.beginTurnLocked()
	s.mu.Unlock()
	logError("save the prompt", a.notes.save(a.host.Own("save the queue of a session"), s))
	s.changed(changeStatus, true)
	a.roundsDropped(dropped)
	go a.runTurn(s, turn, epoch, next)
	return nil
}

func (s *session) takesAnswerLocked(question string) error {
	_, held := s.askDocs.Held()
	switch {
	case s.rec.handingOff():
		return errQuestionBusy
	case s.rec.closed():
		return errClosed
	case !s.takesQuestionLocked(question):
		return errQuestionAnswered
	case s.running && strings.HasPrefix(question, askWhyPart):
		return errQuestionBusy
	case s.running:
		return errQuestionAnswered
	case held:
		return errQuestionHeld
	}
	s.requeueSendingLocked()
	if s.steeringLocked() || s.rec.holds() || s.rec.follows(s.queue) && !s.rec.sends(s.queue) {
		return errQuestionBusy
	}
	return nil
}

func (s *session) takesQuestion(question string) bool {
	defer s.lockLoaded()()
	return s.takesQuestionLocked(question)
}

func (s *session) takesQuestionLocked(question string) bool {
	request, why := strings.CutPrefix(question, askWhyPart)
	if !why {
		return s.rec.askedID() == question
	}
	_, d := s.askDocs.Find(request)
	return d != nil && d.State == askdoc.Rejected
}

func (s *session) steersLocked() bool {
	return s.running && !s.cancelRequested && !s.rec.closed() && s.proc != nil && s.proc.caps.Steer
}

// steerQueued gives a queued prompt to the running turn. It reports false when the prompt is back in the queue.
func (a *app) steerQueued(s *session, id string) bool {
	s.mu.Lock()
	i := slices.IndexFunc(s.queue, func(q queuedPrompt) bool { return q.ID == id })
	if i < 0 {
		s.steerAnsweredLocked()
		s.mu.Unlock()
		return true
	}
	q, p, rec, ok := s.queue[i], s.proc, s.rec, s.steersLocked() && s.queue[i].mayRun()
	s.mu.Unlock()
	end := harness.SteerRefused
	if ok {
		end = a.steer(s, p, rec, q.args())
	}
	s.mu.Lock()
	if i = slices.IndexFunc(s.queue, func(q queuedPrompt) bool { return q.ID == id }); i >= 0 {
		s.queue[i].AfterTool, s.queue[i].Steering, s.queue[i].ready = false, false, nil
		if end != harness.SteerRefused {
			s.queue = slices.Delete(slices.Clone(s.queue), i, i+1)
		}
		if end == harness.SteerUnknown {
			s.rec.addUnsure(q)
		}
	}
	s.steerAnsweredLocked()
	s.mu.Unlock()
	s.changed(changeUpdate, true)
	return end != harness.SteerRefused
}

func (a *app) lockAsideParent(s *session) (func(), error) {
	rec := s.snapshot()
	if !rec.isAside() {
		return func() {}, nil
	}
	a.asideMu.Lock()
	if parent := a.session(rec.ParentSession); parent == nil || parent.snapshot().closed() {
		a.asideMu.Unlock()
		return nil, errParentGone
	}
	return a.asideMu.Unlock, nil
}

func (a *app) runQueuedLocked(s *session) bool {
	var held bool
	s.queue, held = s.rec.holdUnkeyed(s.queue)
	if doc := (docPrompt{app: a, s: s, check: a.docThreads}); doc.claimLocked() {
		go doc.prepare()
	}
	next, ok := s.dequeueLocked()
	if !ok {
		s.mu.Unlock()
		if held {
			s.changed(changeUpdate, true)
		}
		return false
	}
	turn, epoch := s.beginTurnLocked()
	s.mu.Unlock()
	logError("save the prompt", a.notes.save(a.host.Own("save the queue of a session"), s))
	s.changed(changeStatus, true)
	go a.runTurn(s, turn, epoch, next)
	return true
}

func (a *app) cancel(s *session, user bool, by stopper) {
	a.cancelIf(s, user, by, func() bool { return true })
}

func (a *app) cancelIf(s *session, user bool, by stopper, live func() bool) bool {
	s.mu.Lock()
	if !live() {
		s.mu.Unlock()
		return false
	}
	tell := cutTurn{s: s}.dropLocked()
	p, running, cycle, agentID, held := s.proc, s.running, s.cycle, s.rec.AgentSessionID, s.rec.Held
	idle := !running && s.busyLocked()
	epoch, watch := s.epoch, false
	if running {
		s.cancelRequested = true
		if s.rec.stop.attach != nil {
			s.rec.stop.attach()
		} else if p != nil && s.rec.stop.watched != epoch {
			s.rec.stop.watched, watch = epoch, true
		}
		s.recordLocked(actorUser, kindCancel, cancelPayload{SessionRef: harness.SessionRef{SessionID: agentID}, stopper: by})
	}
	if idle || !running && s.ending != nil {
		s.ending = &turnOutcome{cancelled: true}
	}
	if idle {
		s.dropBackgroundLocked()
	}
	s.followedUpLocked()
	if held != nil && !running {
		s.setStatusLocked(statusIdle, "")
		s.ending = nil
	}
	if !running && !s.rec.waitsToContinue() {
		// A retry after a network error ends here.
		s.rec.closeAllDocs(docStopped, "")
	}
	s.mu.Unlock()
	a.watchdog.resetNetRetry(s.snapshot().ID)
	tell()
	if held != nil && !running {
		s.changed(changeStatus, true)
		a.logHeld(s, *held, gateStopped, landgate.ByUser)
	}
	if p != nil && (running || cycle) {
		ctx, cancel := context.WithTimeout(a.host.Own("stop a turn"), callTimeout)
		logError("cancel", p.conn.Cancel(ctx, agentID))
		cancel()
	}
	s.mu.Lock()
	s.cancelPermissionsLocked()
	s.mu.Unlock()
	a.endCalls(s, user)
	s.changed(changeUpdate, running)
	if watch {
		go a.watchStop(s, p, epoch)
	}
	if idle {
		a.settleBackground(s)
	}
	return true
}

// watchStop ends a stopped turn that its agent does not end. Text and requests of an agent name no turn, so the turn stays open while
// the process lives: else what comes late would go into the next turn. A process that works for other sessions is stopped after them.
func (a *app) watchStop(s *session, p *agentProc, epoch int) {
	for wait := envDelay(stopWaitEnv, stopWait); ; wait = stopPoll {
		select {
		case <-a.quit:
			return
		case <-p.exited:
			return
		case <-time.After(wait):
		}
		s.mu.Lock()
		open, told := s.epoch == epoch && s.stoppingLocked(), s.rec.stop.unconfirmed
		s.rec.stop.unconfirmed = open
		s.mu.Unlock()
		if !open {
			return
		}
		if !a.worksForOthers(p, s) {
			a.stopAlone(p, s)
			return
		}
		if !told {
			s.notice(stopNotice, "")
		}
	}
}

// worksForOthers leaves out a session whose own stop is not confirmed, else two of them would wait for each other.
func (a *app) worksForOthers(p *agentProc, s *session) bool {
	a.mu.Lock()
	attaching := p.attaching > 0
	a.mu.Unlock()
	return attaching || slices.ContainsFunc(p.attached(), func(o *session) bool {
		if o == s {
			return false
		}
		o.mu.RLock()
		defer o.mu.RUnlock()
		return len(o.perms) > 0 || o.busyLocked() && !o.rec.stop.unconfirmed
	})
}

// stopAlone takes the idle sessions off the process first, so their next message starts a new one and does not meet this one at its end.
func (a *app) stopAlone(p *agentProc, s *session) {
	a.mu.Lock()
	a.dropSlotsLocked(p)
	a.mu.Unlock()
	for _, o := range p.attached() {
		o.mu.Lock()
		idle := o != s && o.proc == p && !o.busyLocked() && len(o.perms) == 0
		if idle {
			o.dropProcLocked()
		}
		agentID := o.rec.AgentSessionID
		o.mu.Unlock()
		if idle {
			p.unregisterSession(agentID)
			o.changed(changeUpdate, false)
		}
	}
	p.stop()
}

func (a *app) steerText(s *session, text string) {
	s.mu.Lock()
	held := s.running && len(s.openCallsLocked()) > 0
	if held && !slices.ContainsFunc(s.heldTextsLocked(), func(h heldText) bool { return h.text == text }) {
		s.heldTexts = append(s.heldTexts, heldText{turn: s.turn, text: text})
	}
	s.mu.Unlock()
	if !held {
		a.sendSteerText(s, text)
	}
}

func (a *app) sendSteerText(s *session, text string) {
	text, names := s.masks.Text(text)
	s.mu.Lock()
	s.leakLocked(secretsapi.SurfaceTranscript, names)
	p, agentID := s.proc, s.rec.AgentSessionID
	ok := s.running && !s.cancelRequested && !s.rec.closed() && p != nil && p.caps.Steer
	s.mu.Unlock()
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(a.host.Own("send a prompt into a turn"), callTimeout)
	defer cancel()
	end, err := p.conn.Steer(ctx, agentID, harness.Prompt{Blocks: []harness.ContentBlock{{Type: "text", Text: text}}})
	logError("steer", err)
	if end == harness.SteerSent {
		s.mu.Lock()
		s.supersedeLocked()
		s.mu.Unlock()
	}
}

func (a *app) steer(s *session, p *agentProc, rec record, args promptArgs) harness.SteerEnd {
	blocks := promptBlocks(a.withImages(rec.ID, args), rec.Worktree, p.caps.Prompt)
	prompt := harness.Prompt{ID: args.ID, Blocks: slices.Clone(blocks)}
	prompt.Blocks[0].Text = args.Lead + prompt.Blocks[0].Text
	fromTitle := a.senderTitle(args.From)
	if args.From != "" {
		prompt.Blocks[0].Text = fromPrefix(args.From, fromTitle) + prompt.Blocks[0].Text
	}
	if note := s.openNote(args); note != "" {
		prompt.Blocks = slices.Insert(prompt.Blocks, 0, harness.ContentBlock{Type: "text", Text: note})
	}
	prompt.Blocks = sendable(append(prompt.Blocks, voiceBlocks(args)...))
	var w *steerWatch
	if args.From != "" || !args.User {
		w = s.watchSteer(steerSender{from: args.From, title: fromTitle})
	}
	ctx, cancel := context.WithTimeout(a.host.Own("send a prompt into a turn"), callTimeout)
	defer cancel()
	end, err := p.conn.Steer(ctx, rec.AgentSessionID, prompt)
	s.steerAnswered(w, end == harness.SteerSent)
	if end != harness.SteerSent {
		logError("steer", err)
		return end
	}
	s.mu.Lock()
	s.supersedeLocked()
	if args.ready != nil {
		s.rec.openDoc(args.Doc, s.turn, args.ready.told)
	}
	s.recordLocked(promptActor(args.From), kindPrompt, promptPayload{SentPrompt: harness.SentPrompt{SessionID: rec.AgentSessionID, Prompt: blocks}, From: args.From, FromTitle: fromTitle, Steered: true, Sent: args.ID, Voice: args.Voice, Review: args.Review, Relayed: !args.User, At: args.At, Answers: args.Answers})
	s.injected++
	s.mu.Unlock()
	s.changed(changeUpdate, true)
	a.wakeWaiters()
	return end
}

// turnRun is one turn on its way from the queue to its end.
type turnRun struct {
	s     *session
	turn  int
	epoch int
	args  promptArgs

	// A prompt that did not reach the agent goes once more, with the parts that the first try took out of the session.
	resent  bool
	pending []harness.ContentBlock
	front   []harness.ContentBlock

	p       *agentProc
	rec     record
	sha     string
	account string
	blocks  []harness.ContentBlock
	prompt  harness.Prompt
	from    string // the title of the session that sent the prompt
	told    policyTold
	asks    bool // the prompt asks for a title
	sent    queuedPrompt

	res        harness.Ended
	err        error
	retried    bool
	superseded bool
	status     string
	commits    []string
	plan       *donePlan
}

func (a *app) runTurn(s *session, turn, epoch int, args promptArgs) {
	for r := (&turnRun{s: s, turn: turn, epoch: epoch, args: args}); r != nil; {
		r = a.playTurn(r)
	}
}

// playTurn plays one turn and gives the turn that follows at once, or nil.
func (a *app) playTurn(r *turnRun) *turnRun {
	if !a.prepareTurn(r) || !a.runPrompt(r) {
		return nil
	}
	if r.res.Cut() {
		return a.cutTurn(r)
	}
	if !r.s.current(r.epoch) {
		return nil
	}
	c, ok := a.settleTurn(r)
	if !ok {
		return nil
	}
	return a.leaveTurn(r, c)
}

type attachedTurn struct {
	proc *agentProc
	err  error
}

// attachStoppable attaches the agent for a turn. A Stop ends the turn at once, whatever the attach waits for.
func (a *app) attachStoppable(s *session, epoch int) (*agentProc, error, bool) {
	ctx, cancel := context.WithCancel(a.host.Own("start the agent of a session"))
	defer cancel()
	s.mu.Lock()
	if s.epoch != epoch {
		s.mu.Unlock()
		return nil, nil, true
	}
	if s.cancelRequested {
		cancel()
	}
	s.rec.stop.attach = cancel
	s.mu.Unlock()
	done := make(chan attachedTurn, 1)
	go func() {
		time.Sleep(a.attachHold)
		p, err := a.attachTurn(ctx, s, epoch)
		done <- attachedTurn{p, err}
	}()
	var got attachedTurn
	select {
	case got = <-done:
	case <-ctx.Done():
	}
	s.mu.Lock()
	if s.epoch == epoch {
		s.rec.stop.attach = nil
	}
	s.mu.Unlock()
	return got.proc, got.err, a.abandon(s, epoch)
}

func (a *app) attachTurn(ctx context.Context, s *session, epoch int) (*agentProc, error) {
	for range bindAttempts {
		p, err := agentStart{app: a, s: s, mode: detachTurn}.attach(ctx)
		if err != nil || s.bindTurn(epoch, p) {
			return p, err
		}
	}
	return nil, fmt.Errorf("%w before the prompt was sent", errAgentExited)
}

// prepareTurn gets the process and the prompt ready. It reports false when the turn is over before the prompt went out.
func (a *app) prepareTurn(r *turnRun) bool {
	s := r.s
	p, err, over := a.attachStoppable(s, r.epoch)
	if over {
		return false
	}
	if errors.Is(err, errWorktreeRemoved) {
		a.dropGoneTurn(s, r.epoch)
		return false
	}
	if r.args.ready != nil && err == nil && p != r.args.ready.proc {
		err = errDocProcess
	}
	if err != nil {
		s.mu.Lock()
		stale := s.attachFailedLocked(r.epoch, err)
		s.mu.Unlock()
		if !stale {
			a.fail(s, err.Error())
		}
		return false
	}
	r.p, r.rec = p, s.snapshot()
	r.routeSending(p.route)
	if !a.checkpointTurn(r) || a.abandon(s, r.epoch) {
		return false
	}
	a.composePrompt(r)
	r.account = a.usage.Account(agentOf(r.rec).ID())
	ctx, cancel := context.WithTimeout(a.host.Own("run a turn"), callTimeout)
	a.saveNow(ctx, s)
	cancel()
	return true
}

func (a *app) checkpointTurn(r *turnRun) bool {
	if r.resent {
		return true
	}
	s := r.s
	ctx, cancel := context.WithTimeout(a.host.Own("run a turn"), checkpointLimit)
	sha, err := "", error(nil)
	if r.args.ready != nil {
		sha = r.args.ready.sha
	} else {
		sha, err = turnCheckpoint(ctx, r.rec, r.turn)
	}
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: checkpoint:", err)
	}
	r.sha = sha
	s.mu.Lock()
	deleted := s.deleted
	if !deleted && s.epoch == r.epoch {
		s.recordLocked(actorClubmate, kindCheckpoint, checkpointPayload{Turn: r.turn, Sha: sha})
		s.rec.GateSince = cmp.Or(s.rec.GateSince, sha)
	}
	s.mu.Unlock()
	if !deleted {
		return true
	}
	ctx, cancel = context.WithTimeout(a.host.Own("run a turn"), refsTimeout)
	defer cancel()
	if err := dropCheckpoints(ctx, r.rec); err != nil {
		fmt.Fprintln(os.Stderr, "agents: delete checkpoints:", err)
	}
	return false
}

func (a *app) composePrompt(r *turnRun) {
	s, args, rec := r.s, r.args, r.rec
	r.blocks = promptBlocks(a.withImages(rec.ID, args), rec.Worktree, r.p.caps.Prompt)
	blocks := slices.Clone(r.blocks)
	blocks[0].Text = args.Lead + blocks[0].Text
	s.mu.Lock()
	compacted := compactedSince(s.entries, rec.MemoryBlockTurn)
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(a.host.Own("run a turn"), callTimeout)
	defer cancel()
	policies, told := a.policies(ctx, rec, r.turn, compacted)
	r.told, r.asks = told, slices.ContainsFunc(policies, func(b harness.ContentBlock) bool { return b.Text == titleText })
	r.pending = append(r.pending, s.takeMemoryPending()...)
	blocks = slices.Concat(blocks, policies, r.pending, askWaitsBlocks(s))
	if note := s.openNote(args); note != "" {
		blocks = append(blocks, harness.ContentBlock{Type: "text", Text: note})
	}
	blocks = append(blocks, voiceBlocks(args)...)
	r.from = a.senderTitle(args.From)
	from := ""
	if args.From != "" {
		from = fromPrefix(args.From, r.from)
	}
	switch {
	case args.Lead == "" && s.isCommand(args.Text):
		blocks = append(slices.Clip(blocks[1:]), blocks[0])
		if from != "" {
			blocks = slices.Insert(blocks, 0, harness.ContentBlock{Type: "text", Text: from})
		}
	case from != "":
		blocks[0].Text = from + blocks[0].Text
	}
	r.prompt.Blocks = blocks
}

// runPrompt sends the prompt and waits until the agent ends the turn. It reports false when the prompt did not go because the turn was over.
func (a *app) runPrompt(r *turnRun) bool {
	s := r.s
	parentTitle := a.frameParentTitle(r.rec)
	time.Sleep(a.sendHold)
	if !a.recordSent(r, parentTitle) {
		return false
	}
	s.changed(changeUpdate, true)
	r.prompt.Blocks = sendable(r.prompt.Blocks)
	r.prompt.Answered = func() {
		s.mu.Lock()
		if s.epoch == r.epoch {
			s.answered = true
		}
		s.mu.Unlock()
	}
	r.res, r.err = r.p.conn.Prompt(a.host.Own("run a turn"), r.rec.AgentSessionID, r.prompt)
	s.mu.RLock()
	r.superseded = supersededBy(r.err, stuckToolsRe, s.superseded)
	s.mu.RUnlock()
	if r.superseded {
		r.res, r.err = harness.Ended{StopReason: harness.StopEndTurn}, nil
	}
	if retry, ok := a.retryTurn(s, r.rec, r.epoch, r.err); ok {
		r.retried, r.prompt.ID, r.prompt.Blocks = true, "", retry.Prompt
		r.agentSpoke()
		r.res, r.err = r.p.conn.Prompt(a.host.Own("run a turn"), r.rec.AgentSessionID, r.prompt)
	}
	if r.err == nil {
		a.markPoliciesTold(r)
	}
	s.mu.Lock()
	s.answered = true
	s.mu.Unlock()
	return true
}

func (a *app) recordSent(r *turnRun, parentTitle string) bool {
	s, args := r.s, r.args
	s.mu.Lock()
	if a.stopping() {
		s.mu.Unlock()
		return false
	}
	if s.epoch != r.epoch || s.deleted || s.rec.closed() || s.cancelRequested {
		s.mu.Unlock()
		a.abandon(s, r.epoch)
		return false
	}
	defer s.mu.Unlock()
	if r.asks && !r.resent {
		s.rec.TitleAsks++
	}
	for _, text := range []string{s.takeNoneLocked(), s.takeFrameLocked(parentTitle)} {
		if text != "" {
			r.front = slices.Insert(r.front, 0, harness.ContentBlock{Type: "text", Text: text})
		}
	}
	r.prompt.Blocks = slices.Concat(r.front, r.prompt.Blocks)
	gate := args.Gate
	if s.sending != nil {
		r.sent, gate = *s.sending, gate || s.sending.Gate
	} else {
		r.sent = s.queuedLocked(args)
	}
	r.sent.Sending, r.prompt.ID = true, r.sent.ID
	s.recordSentLocked(promptPayload{SentPrompt: harness.SentPrompt{SessionID: r.rec.AgentSessionID, Prompt: r.blocks}, From: args.From, FromTitle: r.from, Voice: args.Voice, Review: args.Review, Relayed: !args.User, At: args.At, Answers: args.Answers, Gate: cmp.Or(args.Message, doneMessage(args, gate))})
	return true
}

func (a *app) markPoliciesTold(r *turnRun) {
	ctx, cancel := context.WithTimeout(a.host.Own("run a turn"), callTimeout)
	defer cancel()
	a.markTold(ctx, r.s, r.told.neighbours)
	a.markHubSeen(ctx, r.s, r.told.hub)
	if r.told.memory {
		a.memory.markMemoryBlock(ctx, r.s, r.turn)
	}
	questionPart(a).markPeople(r.rec.ID, r.told.people)
}

// cutTurn ends a turn whose process went away. A prompt that surely did not go is the head of the queue again and goes once more
// on a new process. A turn that broke is an error, and the usual rule for a retry applies.
func (a *app) cutTurn(r *turnRun) *turnRun {
	s := r.s
	go r.p.stop()
	select {
	case <-r.p.settled:
	case <-a.quit:
	}
	f := endFacts{Failed: true, Broke: true, NotSent: r.res.End == harness.TurnNotSent && !r.retried, Resent: r.resent || r.args.Doc != ""}
	s.mu.Lock()
	if s.deleted || s.rec.closed() {
		s.mu.Unlock()
		return nil
	}
	if f.NotSent {
		r.takeBackLocked()
		// Its text is as old as the process, and it does not go to another one.
		docPrompt{s: s}.unsentLocked(errDocProcess.Error())
	}
	over := s.epoch != r.epoch || a.stopping()
	f.Cancelled = s.cancelRequested
	v := settle(f)
	s.mu.Unlock()
	switch {
	case over:
		s.changed(changeUpdate, true)
		return nil
	case a.abandon(s, r.epoch):
		return nil // a Stop that the agent did not confirm ends its process, and this is not an error
	case v.End == endNext:
		s.changed(changeUpdate, true)
		return &turnRun{s: s, turn: r.turn, epoch: r.epoch, args: r.args, resent: true, pending: r.pending, front: r.front, sha: r.sha}
	}
	a.breakTurn(r, v)
	return nil
}

// takeBackLocked puts a prompt that did not go at the head of the queue again, with its id.
func (r *turnRun) takeBackLocked() {
	s := r.s
	s.rec.unanswered = nil
	s.rec.dropDoc(r.sent.Doc)
	s.recordTurnLocked(r.turn, actorClubmate, kindUnsent, unsentPayload{Prompt: r.sent.ID})
	if s.epoch == r.epoch {
		s.sending, s.answered, s.late = &r.sent, false, false
		return
	}
	q := r.sent
	q.Sending, q.ready = false, nil
	s.queue = slices.Insert(s.queue, 0, q)
}

func (a *app) breakTurn(r *turnRun, v turnVerdict) {
	s := r.s
	s.mu.Lock()
	if s.epoch != r.epoch || s.rec.closed() {
		s.mu.Unlock()
		return
	}
	reason := cmp.Or(s.rec.after.broke, r.err.Error())
	s.requeueSendingLocked()
	s.running, s.rec.unanswered = false, nil
	s.endTextsLocked()
	s.log.Flush()
	s.refuseCallsLocked()
	s.recordLocked(actorClubmate, kindError, turnEndPayload{Error: reason})
	s.setStatusLocked(statusError, reason)
	ended := s.turnLocked()
	t := s.rec.keepTail(v, r.turn, nil)
	s.mu.Unlock()
	a.logRefusals(s)
	again := a.retryNetwork(s, r.err)
	if !again {
		s.mu.Lock()
		s.rec.closeDocs(r.turn, docFailed, reason)
		s.mu.Unlock()
	}
	v.Notify = !again && v.Notify
	a.doneTail(s, v, t, ended)
}

// turnClose is what the lock that ended a turn leaves for the work after it.
type turnClose struct {
	v         turnVerdict
	tail      turnTail
	ended     agentsapi.Turn
	at        time.Time
	closed    bool
	cancelled bool
	edited    bool
	prior     *heldTurn
	next      *turnRun
}

// settleTurn looks at what the turn did and ends it. It reports false when another turn took the place of this one.
func (a *app) settleTurn(r *turnRun) (turnClose, bool) {
	s, rec := r.s, r.rec
	s.awaitSteer(callTimeout)
	s.mu.Lock()
	s.endTextsLocked()
	s.mu.Unlock()
	if r.err != nil {
		r.status = failureStatus(r.err)
		if authErr := a.authRequired(rec.ID, r.p, r.err); authErr != nil {
			r.status = authErr.Error()
		}
	}
	a.endSnapshot(s, rec, r.turn, r.sha)
	r.commits = attributeTurn(a.host.Own("run a turn"), rec, r.turn, r.sha, r.args.Text)
	a.logUngatedMain(rec, r.commits)
	a.pruneBackground(s)
	a.planTurn(r)
	if a.usage.Account(agentOf(rec).ID()) != r.account {
		r.account = ""
	}
	a.lockDropped(s)
	defer s.mu.Unlock()
	if s.epoch != r.epoch {
		return turnClose{}, false
	}
	return r.endLocked(), true
}

// planTurn asks the Done gates about a turn that looks over.
func (a *app) planTurn(r *turnRun) {
	s := r.s
	s.mu.Lock()
	cancelled := s.stoppedLocked(r.res.StopReason)
	s.mu.Unlock()
	a.tellFindings(s, cancelled)
	s.mu.Lock()
	if r.err == nil && !cancelled && s.epoch == r.epoch && !s.rec.closed() {
		s.followRefusalLocked(r.res.StopReason)
	}
	ends := r.err == nil && !s.rec.closed() && (cancelled || !s.rec.follows(s.queue)) && s.rec.Status != statusWaiting && len(s.background) == 0 && !s.late
	s.mu.Unlock()
	if ends {
		p := a.planDone(s, cancelled)
		r.plan = &p
	}
}

func (r *turnRun) proves(cancelled bool) bool {
	return r.err == nil && !cancelled && !r.superseded && runtime.TurnProves(r.args.Text)
}

func (r *turnRun) endLocked() turnClose {
	s := r.s
	s.endTextsLocked()
	s.log.Flush()
	if len(r.commits) > 0 {
		s.recordLocked(actorClubmate, kindCommits, commitsPayload{Turn: r.turn, Commits: r.commits})
	}
	s.running, s.rec.unanswered = false, nil
	s.followedUpLocked()
	c := turnClose{closed: s.rec.closed(), cancelled: s.stoppedLocked(r.res.StopReason), edited: s.edited, prior: s.rec.Held}
	if c.cancelled && r.plan != nil {
		r.plan = &donePlan{stop: true}
	}
	if r.proves(c.cancelled) {
		s.rec.Served = &agentsapi.Served{Runtime: agentOf(s.rec).ID(), Model: cmp.Or(s.rec.ModelName, s.rec.ModelID), Since: s.started.UTC(), Account: r.account}
	}
	if r.res.End == harness.TurnUnknown && !r.retried {
		s.recordLocked(actorClubmate, kindUnsent, unsentPayload{Prompt: r.sent.ID})
		s.rec.addUnsure(r.sent)
	}
	if r.err == nil {
		end := docDone
		if c.cancelled {
			end = docStopped
		}
		s.rec.closeDocs(r.turn, end, "")
	}
	late := !c.closed && !c.cancelled && s.late
	s.queue, _ = s.rec.holdUnkeyed(s.queue)
	if !late {
		s.refuseCallsLocked()
	}
	if !c.closed {
		s.rec.AuthWait = needsSignIn(r.err) && s.rec.Night == ""
	}
	cycle := late && (r.err != nil || !s.rec.follows(s.queue))
	c.v = settle(r.factsLocked(c, cycle))
	r.applyLocked(&c, cycle)
	c.ended, c.at = s.turnLocked(), s.rec.UpdatedAt
	c.ended.Stopped = c.cancelled
	release := ""
	if r.plan != nil {
		release = r.plan.release
	}
	c.tail = s.rec.keepTail(c.v, r.turn, freed(c.prior, release))
	return c
}

func (r *turnRun) factsLocked(c turnClose, cycle bool) endFacts {
	s := r.s
	f := endFacts{
		Closed: c.closed, Failed: r.err != nil, Cancelled: c.cancelled,
		Runs:    s.rec.sends(s.queue) && !s.steeringLocked(),
		Now:     len(s.queue) > 0 && s.queue[0].Now,
		Works:   cycle || s.rec.Status == statusWaiting || s.busyLocked(),
		Planned: r.plan != nil,
	}
	if r.plan != nil {
		f.Held, f.Stale = s.holdsLocked(*r.plan)
	}
	return f
}

func (r *turnRun) applyLocked(c *turnClose, cycle bool) {
	s := r.s
	if c.v.End == endFailed {
		s.recordLocked(actorClubmate, kindTurnEnd, turnEndPayload{Error: r.err.Error()})
		s.setStatusLocked(statusError, r.status)
	} else {
		s.recordLocked(s.actor(), kindTurnEnd, turnEndPayload{StopReason: r.res.StopReason})
	}
	if cycle {
		s.cycle, s.started = true, time.Now()
	}
	switch c.v.End {
	case endNext:
		args, _ := s.dequeueLocked()
		turn, epoch := s.beginTurnLocked()
		c.next = &turnRun{s: s, turn: turn, epoch: epoch, args: args}
	case endBackground, endCancelled:
		if s.rec.Status != statusWaiting {
			s.setStatusLocked(statusRunning, "")
		}
		s.ending = &turnOutcome{cancelled: c.cancelled}
	case endStale:
		s.ending = nil
		if r.plan == nil {
			s.ending = &turnOutcome{cancelled: c.cancelled}
		}
	case endHeld, endFinished:
		s.ending = nil
		s.applyPlanLocked(*r.plan, c.v.End == endHeld)
	}
}

// goesOnAfter sets the network retry of a failed turn, and says if the person gets a notification.
func (a *app) goesOnAfter(r *turnRun, c turnClose) bool {
	if r.err != nil {
		return !c.cancelled && !a.retryNetwork(r.s, r.err) && c.v.Notify
	}
	a.watchdog.resetNetRetry(r.rec.ID)
	if !c.closed && r.proves(c.cancelled) {
		a.loginWorks(agentOf(r.rec).ID())
	}
	return c.v.Notify
}

// leaveTurn does what follows the end of a turn and gives the turn that starts now, or nil.
func (a *app) leaveTurn(r *turnRun, c turnClose) *turnRun {
	s, finished := r.s, c.v.End == endFinished
	limit := a.limitWait.planLimitWait(s, r.err, c.closed || c.cancelled, r.turn, c.at)
	c.ended.Continues = a.continuesAfter(s, r.err, c.closed || c.cancelled, limit)
	if r.err != nil && !c.ended.Continues {
		s.mu.Lock()
		s.rec.closeDocs(r.turn, docFailed, cmp.Or(r.status, r.err.Error()))
		s.mu.Unlock()
	}
	a.logRefusals(s)
	if finished {
		a.closeHeldRound(s.doneHold(), c.prior)
	}
	a.tellEnd(s, c.v, c.ended)
	notify := a.goesOnAfter(r, c)
	if notify && !finished {
		a.notifyEnd(s, c.ended)
	}
	a.limitWait.settleLimitWait(s, limit)
	if notify && finished {
		a.notifyEnd(s, c.ended)
	}
	s.changed(changeStatus, true)
	if r.err == nil && !c.cancelled && !c.closed {
		a.firstSteps.firstTurnDone(s, r.turn)
	}
	if c.edited && r.rec.Night == "" {
		a.checktime(r.rec)
	}
	a.runTail(s, c.tail, false)
	if c.v.End == endHeld {
		a.holdOn(s, *r.plan, c.prior)
	}
	if c.v.End == endStale {
		a.finishTurn(s)
	} else if c.next == nil {
		go a.rehookSession(s)
	}
	if c.next == nil && !c.closed && r.err == nil {
		docPrompt{app: a, s: s, check: a.docThreads}.start(c.cancelled)
	}
	return c.next
}

func (a *app) lockDropped(s *session) {
	s.mu.Lock()
	if !s.late {
		return
	}
	s.mu.Unlock()
	a.dropEnded(s)
	s.mu.Lock()
}

func (a *app) retryTurn(s *session, rec record, epoch int, err error) (harness.SentPrompt, bool) {
	reason, ok := retryReason(err, rec.Night != "")
	if !ok {
		return harness.SentPrompt{}, false
	}
	s.notice(retryNotice, reason)
	time.Sleep(retryDelay)
	req := harness.SentPrompt{SessionID: rec.AgentSessionID, Prompt: []harness.ContentBlock{{Type: "text", Text: fmt.Sprintf(retryFormat, reason)}}}
	s.mu.Lock()
	ok = s.epoch == epoch && !s.cancelRequested && !s.rec.closed() && !s.deleted
	if ok {
		s.answered, s.late = false, false
		s.recordLocked(actorClubmate, kindPrompt, promptPayload{SentPrompt: req, Steered: true})
	}
	s.mu.Unlock()
	if ok {
		s.changed(changeUpdate, true)
	}
	return req, ok
}

func (a *app) dropGoneTurn(s *session, epoch int) {
	s.mu.Lock()
	if s.epoch != epoch || s.rec.closed() {
		s.mu.Unlock()
		return
	}
	s.running = false
	s.cancelRequested = false
	unread, rec := s.unreadLocked(), s.rec
	s.rec.closeAllDocs(docFailed, errWorktreeRemoved.Error())
	for _, q := range unread {
		if q.Doc != "" {
			s.rec.unsentDoc(q.Doc, errWorktreeRemoved.Error())
		}
	}
	s.sending = nil
	s.queue = nil
	s.refuseCallsLocked()
	s.ending = nil
	s.setStatusLocked(statusDone, "")
	s.rec.dropQuestion()
	ended := s.turnLocked()
	s.mu.Unlock()
	s.notice(notSentGone, errWorktreeRemoved.Error())
	a.logRefusals(s)
	s.turned(ended)
	s.changed(changeStatus, true)
	a.notifyEnd(s, ended)
	a.tellDropped(rec, fromAgents(unread), droppedRemoved)
	a.questions.Lost(promptIDs(unread))
}

func (s *session) attachFailedLocked(epoch int, err error) bool {
	if s.epoch != epoch {
		return true
	}
	if !errors.Is(err, errSignIn) && !needsSignIn(err) {
		docPrompt{s: s}.unsentLocked(err.Error())
	}
	s.requeueSendingLocked()
	if s.cancelRequested {
		s.unqueueMessageLocked("")
	}
	return false
}

func (a *app) abandon(s *session, epoch int) bool {
	s.mu.Lock()
	switch {
	case s.epoch != epoch:
		s.mu.Unlock()
		return true
	case s.deleted || s.rec.closed():
		s.running = false
		s.mu.Unlock()
		return true
	case s.cancelRequested:
		s.running, s.rec.stop.unconfirmed, s.rec.unanswered = false, false, nil
		if s.sending != nil && s.sending.Auto {
			s.sending = nil
		}
		s.requeueSendingLocked()
		s.unqueueMessageLocked("")
		if w := s.rec.LimitWait; w != nil && w.Fired {
			s.rec.LimitWait = nil
		}
		s.rec.closeAllDocs(docStopped, "")
		s.recordLocked(actorUser, kindTurnEnd, turnEndPayload{StopReason: harness.StopCancelled})
		prior := s.rec.Held
		stopped := false
		if s.rec.Status == statusWaiting {
			s.ending = &turnOutcome{cancelled: true}
		} else {
			stopped, _ = s.finishLocked(donePlan{stop: true})
		}
		ended := s.turnLocked()
		ended.Stopped = true
		sendNow := len(s.queue) > 0 && s.queue[0].Now
		s.mu.Unlock()
		if !stopped {
			s.turned(ended)
		}
		s.changed(changeStatus, true)
		if stopped && prior != nil {
			a.logHeld(s, *prior, gateStopped, landgate.ByUser)
		}
		if sendNow {
			logError("send the next prompt", a.submitQueued(s))
		}
		return true
	}
	s.mu.Unlock()
	return false
}

func (a *app) checktime(rec record) {
	ctx, cancel := context.WithTimeout(a.host.Own("reload the files after a turn"), callTimeout)
	defer cancel()
	if err := a.host.RunCommand(ctx, checktimeCmd, rec.Workspace, map[string]string{"root": rec.Worktree}, nil); err != nil {
		fmt.Fprintln(os.Stderr, "agents: checktime:", err)
	}
}

// stoppingLocked says that the user stopped this turn and the agent has not ended it.
func (s *session) stoppingLocked() bool {
	return s.running && s.cancelRequested
}

func (s *session) runsOnLocked(p *agentProc) bool {
	return s.bound.proc == p && s.bound.epoch == s.epoch
}

func (s *session) bindTurn(epoch int, p *agentProc) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.epoch != epoch {
		return true
	}
	if !p.alive() {
		return false
	}
	s.bound, s.rec.after.broke = boundTurn{proc: p, epoch: epoch}, ""
	return true
}

func (s *session) cutTurnLocked() {
	s.epoch++
	s.requeueSendingLocked()
}

func (s *session) beginTurnLocked() (int, int) {
	s.epoch++
	s.running = true
	s.cycle = false
	s.cancelRequested, s.rec.stop.unconfirmed, s.rec.stop.attach = false, false, nil
	s.started = time.Now()
	s.turn++
	s.rec.turnDocs(s.turn, s.sending != nil && (s.sending.Auto || s.sending.Continues))
	s.rec.dropVerdict()
	s.stampRecLocked()
	s.superseded = nil
	s.steerer = nil
	s.asked = false
	s.refused = ""
	s.rec.Served = nil
	s.noted = s.rec.discusses() && s.sending != nil && s.sending.Text == s.rec.discussNote()
	s.ending = nil
	s.answered, s.late = false, false
	if s.sending == nil || !s.sending.Gate {
		if h := s.rec.Held; h != nil && h.holding() {
			s.rec.HeldGate = h.Gate
		}
		s.rec.Held = nil
	}
	if w := s.rec.LimitWait; w != nil && !w.Fired {
		s.rec.LimitWait = nil
	}
	s.settleLocked()
	if s.began != nil {
		s.began(s.rec.ID)
	}
	return s.turn, s.epoch
}

func (a *app) stopping() bool {
	if a.halting.Load() {
		return true
	}
	select {
	case <-a.quit:
		return true
	default:
		return false
	}
}

func (s *session) current(epoch int) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.epoch == epoch
}

func (s *session) supersedeLocked() {
	for _, en := range slices.Backward(s.entries) {
		if en.Turn != s.turn {
			break
		}
		var status string
		if en.Kind != entryTool || json.Unmarshal(en.Tool["status"], &status) == nil && (status == "completed" || status == "failed") {
			continue
		}
		if s.superseded == nil {
			s.superseded = map[string]bool{}
		}
		s.superseded[en.ID] = true
	}
}

func (a *app) senderTitle(id string) string {
	if id == "" || id == unknownCaller {
		return ""
	}
	if s := a.session(id); s != nil {
		return s.snapshot().Title
	}
	return ""
}

func fromPrefix(id, title string) string {
	if id == unknownCaller {
		return fromUnknown
	}
	return fmt.Sprintf(fromFormat, title, id)
}

func promptActor(from string) string {
	if from == "" {
		return actorUser
	}
	return "agent:" + from
}

func voiceBlocks(args promptArgs) []harness.ContentBlock {
	if _, assistant := voiceHeard(args.Voice, args.Text); !args.Voice || assistant {
		return nil
	}
	return []harness.ContentBlock{{Type: "text", Text: voiceText}}
}

func promptBlocks(args promptArgs, root string, caps harness.PromptCaps) []harness.ContentBlock {
	blocks := []harness.ContentBlock{{Type: "text", Text: args.Text}}
	for _, att := range args.Attachments {
		path := att.Path
		if path != "" && !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		uri := (&url.URL{Scheme: "file", Path: path}).String()
		switch att.Kind {
		case "image":
			source := att.Source != "" && files.IsFile(att.Source)
			if caps.Image {
				blocks = append(blocks, harness.ContentBlock{Type: "image", Data: att.Data, MimeType: att.MimeType})
			}
			if source {
				blocks = append(blocks, harness.ContentBlock{Type: "resource_link", URI: (&url.URL{Scheme: "file", Path: att.Source}).String(), Name: filepath.Base(att.Source)})
			}
			if !caps.Image && !source {
				blocks = append(blocks, harness.ContentBlock{Type: "text", Text: imageOmitted})
			}
		case "file":
			if caps.EmbeddedContext {
				if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() <= embedLimit {
					if data, err := os.ReadFile(path); err == nil && utf8.Valid(data) {
						blocks = append(blocks, harness.ContentBlock{Type: "resource", Resource: &harness.TextResourceContents{URI: uri, Text: string(data)}})
						continue
					}
				}
			}
			blocks = append(blocks, harness.ContentBlock{Type: "resource_link", URI: uri, Name: filepath.Base(path)})
		case "selection":
			lines := strconv.Itoa(att.StartLine) + "-" + strconv.Itoa(att.EndLine)
			if caps.EmbeddedContext {
				blocks = append(blocks, harness.ContentBlock{Type: "resource", Resource: &harness.TextResourceContents{URI: uri + "#L" + lines, Text: att.Text}})
				continue
			}
			blocks = append(blocks, harness.ContentBlock{Type: "text", Text: path + ":" + lines + "\n```\n" + att.Text + "\n```"})
		case "review", "page":
			blocks = append(blocks, harness.ContentBlock{Type: "text", Text: att.Text})
		}
	}
	return blocks
}

func (s *session) isCommand(text string) bool {
	words := strings.Fields(text)
	if len(words) == 0 {
		return false
	}
	name, ok := strings.CutPrefix(words[0], "/")
	if !ok {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	return name != "" && slices.ContainsFunc(s.commands, func(c harness.AvailableCommand) bool { return c.Name == name })
}

func sendable(blocks []harness.ContentBlock) []harness.ContentBlock {
	return slices.DeleteFunc(slices.Clone(blocks), func(b harness.ContentBlock) bool { return b.Type == "text" && b.Text == "" })
}
