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
	"clubmate/pkg/texts"
	"clubmate/plugins/agents/acp"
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
	case s.rec.closed():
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
	if s.steeringLocked() || s.rec.unsaved || len(s.queue) > 0 && !s.rec.sends(s.queue) {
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
	return s.running && !s.cancelRequested && !s.rec.closed() && s.proc != nil && s.proc.steering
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
	end := steerRefused
	if ok {
		end = a.steer(s, p, rec, q.args())
	}
	s.mu.Lock()
	if i = slices.IndexFunc(s.queue, func(q queuedPrompt) bool { return q.ID == id }); i >= 0 {
		s.queue[i].AfterTool, s.queue[i].Steering = false, false
		if end != steerRefused {
			s.queue = slices.Delete(slices.Clone(s.queue), i, i+1)
		}
		if end == steerUnknown {
			q.AfterTool, q.Steering = false, false
			s.rec.Unsure = append(slices.Clone(s.rec.Unsure), q)
		}
	}
	s.steerAnsweredLocked()
	s.mu.Unlock()
	s.changed(changeUpdate, true)
	return end != steerRefused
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
		s.recordLocked(actorUser, kindCancel, cancelPayload{SessionRequest: acp.SessionRequest{SessionID: agentID}, stopper: by})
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
	s.mu.Unlock()
	a.watchdog.resetNetRetry(s.snapshot().ID)
	if held != nil && !running {
		s.changed(changeStatus, true)
		a.logHeld(s, *held, gateStopped, landgate.ByUser)
	}
	if p != nil && (running || cycle) {
		if err := p.conn.Notify(acp.MethodSessionCancel, acp.SessionRequest{SessionID: agentID}); err != nil {
			fmt.Fprintln(os.Stderr, "agents: cancel:", err)
		}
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
	ok := s.running && !s.cancelRequested && !s.rec.closed() && p != nil && p.steering
	s.mu.Unlock()
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(a.host.Own("send a prompt into a turn"), callTimeout)
	defer cancel()
	var res acp.SteerResponse
	if err := p.conn.Call(ctx, acp.MethodSessionSteering, acp.NewSteerRequest(agentID, []acp.ContentBlock{{Type: "text", Text: text}}), &res); err != nil {
		fmt.Fprintln(os.Stderr, "agents: steer:", err)
		return
	}
	if res.Outcome == acp.SteerInjected {
		s.mu.Lock()
		s.supersedeLocked()
		s.mu.Unlock()
	}
}

func (a *app) steer(s *session, p *agentProc, rec record, args promptArgs) steerEnd {
	blocks := promptBlocks(a.withImages(rec.ID, args), rec.Worktree, p.caps.PromptCapabilities)
	req := acp.NewSteerRequest(rec.AgentSessionID, slices.Clone(blocks))
	req.Prompt[0].Text = args.Lead + req.Prompt[0].Text
	fromTitle := a.senderTitle(args.From)
	if args.From != "" {
		req.Prompt[0].Text = fromPrefix(args.From, fromTitle) + req.Prompt[0].Text
	}
	if note := s.openNote(args); note != "" {
		req.Prompt = slices.Insert(req.Prompt, 0, acp.ContentBlock{Type: "text", Text: note})
	}
	req.Prompt = sendable(append(req.Prompt, voiceBlocks(args)...))
	var w *steerWatch
	if args.From != "" || !args.User {
		w = s.watchSteer(steerSender{from: args.From, title: fromTitle})
	}
	ctx, cancel := context.WithTimeout(a.host.Own("send a prompt into a turn"), callTimeout)
	defer cancel()
	var res acp.SteerResponse
	err := p.conn.Call(ctx, acp.MethodSessionSteering, req, &res)
	end := steerEndOf(res.Outcome, err)
	s.steerAnswered(w, end == steerSent)
	if end != steerSent {
		logError("steer", err)
		return end
	}
	s.mu.Lock()
	s.supersedeLocked()
	s.recordLocked(promptActor(args.From), kindPrompt, promptPayload{PromptRequest: acp.PromptRequest{SessionID: rec.AgentSessionID, Prompt: blocks}, From: args.From, FromTitle: fromTitle, Steered: true, Sent: args.ID, Voice: args.Voice, Review: args.Review, Relayed: !args.User, At: args.At, Answers: args.Answers})
	s.injected++
	s.mu.Unlock()
	s.changed(changeUpdate, true)
	a.wakeWaiters()
	return end
}

func (a *app) runTurn(s *session, turn, epoch int, args promptArgs) {
	for turn > 0 {
		turn, epoch, args = a.playTurn(s, turn, epoch, args)
	}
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
		p, err := a.attach(ctx, s)
		if err == nil && (a.hookTurn(s) || a.envTurn(s)) {
			p, err = a.attach(ctx, s)
		}
		if err != nil || s.bindTurn(epoch, p) {
			return p, err
		}
	}
	return nil, fmt.Errorf("%w before the prompt was sent", errAgentExited)
}

func (a *app) playTurn(s *session, turn, epoch int, args promptArgs) (int, int, promptArgs) {
	p, err, over := a.attachStoppable(s, epoch)
	if over {
		return 0, 0, promptArgs{}
	}
	if errors.Is(err, errWorktreeRemoved) {
		a.dropGoneTurn(s, epoch)
		return 0, 0, promptArgs{}
	}
	if err != nil {
		s.mu.Lock()
		stale := s.attachFailedLocked(epoch)
		s.mu.Unlock()
		if !stale {
			a.fail(s, err.Error())
		}
		return 0, 0, promptArgs{}
	}
	rec := s.snapshot()
	ctx, cancel := context.WithTimeout(a.host.Own("run a turn"), checkpointLimit)
	sha, err := turnCheckpoint(ctx, rec, turn)
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: checkpoint:", err)
	}
	s.mu.Lock()
	deleted := s.deleted
	if !deleted && s.epoch == epoch {
		s.recordLocked(actorClubmate, kindCheckpoint, checkpointPayload{Turn: turn, Sha: sha})
		s.rec.GateSince = cmp.Or(s.rec.GateSince, sha)
	}
	s.mu.Unlock()
	if deleted {
		ctx, cancel := context.WithTimeout(a.host.Own("run a turn"), refsTimeout)
		defer cancel()
		if err := dropCheckpoints(ctx, rec); err != nil {
			fmt.Fprintln(os.Stderr, "agents: delete checkpoints:", err)
		}
		return 0, 0, promptArgs{}
	}
	if a.abandon(s, epoch) {
		return 0, 0, promptArgs{}
	}
	blocks := promptBlocks(a.withImages(rec.ID, args), rec.Worktree, p.caps.PromptCapabilities)
	req := acp.PromptRequest{SessionID: rec.AgentSessionID, Prompt: slices.Clone(blocks)}
	req.Prompt[0].Text = args.Lead + req.Prompt[0].Text
	fromTitle := a.senderTitle(args.From)
	s.mu.Lock()
	compacted := compactedSince(s.entries, rec.MemoryBlockTurn)
	s.mu.Unlock()
	ctx, cancel = context.WithTimeout(a.host.Own("run a turn"), callTimeout)
	policies, told := a.policies(ctx, rec, turn, compacted)
	asksTitle := slices.ContainsFunc(policies, func(b acp.ContentBlock) bool { return b.Text == titleText })
	req.Prompt = append(slices.Clip(req.Prompt), policies...)
	req.Prompt = append(req.Prompt, s.takeMemoryPending()...)
	req.Prompt = append(req.Prompt, askWaitsBlocks(s)...)
	if note := s.openNote(args); note != "" {
		req.Prompt = append(req.Prompt, acp.ContentBlock{Type: "text", Text: note})
	}
	req.Prompt = append(req.Prompt, voiceBlocks(args)...)
	cancel()
	if args.Lead == "" && s.isCommand(args.Text) {
		req.Prompt = append(slices.Clip(req.Prompt[1:]), req.Prompt[0])
		if args.From != "" {
			req.Prompt = slices.Insert(req.Prompt, 0, acp.ContentBlock{Type: "text", Text: fromPrefix(args.From, fromTitle)})
		}
	} else if args.From != "" {
		req.Prompt[0].Text = fromPrefix(args.From, fromTitle) + req.Prompt[0].Text
	}
	ctx, cancel = context.WithTimeout(a.host.Own("run a turn"), callTimeout)
	a.saveNow(ctx, s)
	cancel()
	parentTitle := a.frameParentTitle(rec)
	time.Sleep(a.sendHold)
	s.mu.Lock()
	if a.stopping() {
		s.mu.Unlock()
		return 0, 0, promptArgs{}
	}
	if s.epoch != epoch || s.deleted || s.rec.closed() || s.cancelRequested {
		s.mu.Unlock()
		a.abandon(s, epoch)
		return 0, 0, promptArgs{}
	}
	if asksTitle {
		s.rec.TitleAsks++
	}
	if none := s.takeNoneLocked(); none != "" {
		req.Prompt = slices.Insert(slices.Clip(req.Prompt), 0, acp.ContentBlock{Type: "text", Text: none})
	}
	if frame := s.takeFrameLocked(parentTitle); frame != "" {
		req.Prompt = slices.Insert(slices.Clip(req.Prompt), 0, acp.ContentBlock{Type: "text", Text: frame})
	}
	s.recordSentLocked(promptPayload{PromptRequest: acp.PromptRequest{SessionID: rec.AgentSessionID, Prompt: blocks}, From: args.From, FromTitle: fromTitle, Voice: args.Voice, Review: args.Review, Relayed: !args.User, At: args.At, Answers: args.Answers, Gate: cmp.Or(args.Message, doneMessage(args, args.Gate || s.sending != nil && s.sending.Gate))})
	s.mu.Unlock()
	s.changed(changeUpdate, true)
	req.Prompt = sendable(req.Prompt)
	var res acp.PromptResponse
	answered := acp.WithAnswered(a.host.Own("run a turn"), func() {
		s.mu.Lock()
		if s.epoch == epoch {
			s.answered = true
		}
		s.mu.Unlock()
	})
	err = p.conn.Call(answered, acp.MethodSessionPrompt, req, &res)
	superseded := s.supersededOnly(err)
	if superseded {
		err, res = nil, acp.PromptResponse{StopReason: acp.StopEndTurn}
	}
	if retry, ok := a.retryTurn(s, rec, epoch, err); ok {
		res = acp.PromptResponse{}
		err = p.conn.Call(answered, acp.MethodSessionPrompt, retry, &res)
	}
	if err == nil {
		ctx, cancel = context.WithTimeout(a.host.Own("run a turn"), callTimeout)
		a.markTold(ctx, s, told.neighbours)
		a.markHubSeen(ctx, s, told.hub)
		if told.memory {
			a.memory.markMemoryBlock(ctx, s, turn)
		}
		questionPart(a).markPeople(rec.ID, told.people)
		cancel()
	}
	s.mu.Lock()
	s.answered = true
	s.mu.Unlock()
	if errors.Is(err, acp.ErrClosed) {
		go p.stop()
		return 0, 0, promptArgs{}
	}
	if !s.current(epoch) {
		return 0, 0, promptArgs{}
	}
	s.awaitSteer(callTimeout)
	s.mu.Lock()
	s.endTextsLocked()
	s.mu.Unlock()
	status := ""
	if err != nil {
		status = failureStatus(err)
		if authErr := a.authRequired(rec.ID, p, err); authErr != nil {
			status = authErr.Error()
		}
	}
	a.endSnapshot(s, rec, turn, sha)
	commits := attributeTurn(a.host.Own("run a turn"), rec, turn, sha, args.Text)
	a.logUngatedMain(rec, commits)
	a.pruneBackground(s)
	s.mu.Lock()
	cancelled := s.stoppedLocked(res.StopReason)
	s.mu.Unlock()
	a.tellFindings(s, cancelled)
	s.mu.Lock()
	if err == nil && !cancelled && s.epoch == epoch && !s.rec.closed() {
		s.followRefusalLocked(res.StopReason)
	}
	ends := err == nil && !s.rec.closed() && (cancelled || len(s.queue) == 0) && s.rec.Status != statusWaiting && len(s.background) == 0 && !s.late
	s.mu.Unlock()
	var plan *donePlan
	if ends {
		p := a.planDone(s, cancelled)
		plan = &p
	}
	a.lockDropped(s)
	if s.epoch != epoch {
		s.mu.Unlock()
		return 0, 0, promptArgs{}
	}
	s.endTextsLocked()
	s.log.Flush()
	if len(commits) > 0 {
		s.recordLocked(actorClubmate, kindCommits, commitsPayload{Turn: turn, Commits: commits})
	}
	s.running = false
	s.followedUpLocked()
	edited := s.edited
	var next promptArgs
	nextTurn, nextEpoch, finished, held, settle, stale := 0, 0, false, false, false, false
	cancelled = s.stoppedLocked(res.StopReason)
	if cancelled && plan != nil {
		plan = &donePlan{stop: true}
	}
	if err == nil && !cancelled && !superseded && runtime.TurnProves(args.Text) {
		s.rec.Served = &agentsapi.Served{Runtime: agentOf(s.rec).ID(), Model: cmp.Or(s.rec.ModelName, s.rec.ModelID), Since: s.started.UTC()}
	}
	late := !s.rec.closed() && !cancelled && s.late
	s.queue, _ = s.rec.holdUnkeyed(s.queue)
	handover := late && (err != nil || len(s.queue) == 0)
	if !late {
		s.refuseCallsLocked()
	}
	prior := s.rec.Held
	if !s.rec.closed() {
		s.rec.AuthWait = needsSignIn(err) && s.rec.Night == ""
	}
	switch {
	case s.rec.closed():
		s.recordLocked(s.actor(), kindTurnEnd, turnEndPayload{StopReason: res.StopReason})
	case err != nil:
		s.recordLocked(actorClubmate, kindTurnEnd, turnEndPayload{Error: err.Error()})
		s.setStatusLocked(statusError, status)
		if handover {
			s.cycle, s.started = true, time.Now()
		}
	case s.rec.sends(s.queue) && (!cancelled || s.queue[0].Now) && !s.steeringLocked():
		s.recordLocked(s.actor(), kindTurnEnd, turnEndPayload{StopReason: res.StopReason})
		next, _ = s.dequeueLocked()
		nextTurn, nextEpoch = s.beginTurnLocked()
	default:
		s.recordLocked(s.actor(), kindTurnEnd, turnEndPayload{StopReason: res.StopReason})
		if handover {
			s.cycle, s.started = true, time.Now()
		}
		switch {
		case s.rec.Status == statusWaiting:
			s.ending = &turnOutcome{cancelled: cancelled}
		case s.busyLocked():
			s.setStatusLocked(statusRunning, "")
			s.ending = &turnOutcome{cancelled: cancelled}
		case plan == nil:
			s.ending = &turnOutcome{cancelled: cancelled}
			settle = true
		default:
			held, stale = s.finishLocked(*plan)
			finished = !held
		}
	}
	closed, ended, endedAt := s.rec.closed(), s.turnLocked(), s.rec.UpdatedAt
	ended.Stopped = cancelled
	s.mu.Unlock()
	limit := a.limitWait.planLimitWait(s, err, closed || cancelled, turn, endedAt)
	ended.Continues = a.continuesAfter(s, err, closed || cancelled, limit)
	a.logRefusals(s)
	if finished {
		a.closeHeldRound(s.doneHold(), prior)
	}
	if !closed && !held && !settle {
		s.turned(ended)
	}
	if err != nil {
		if !cancelled && !a.retryNetwork(s, err) && !closed {
			a.notifyEnd(s, ended)
		}
	} else {
		a.watchdog.resetNetRetry(rec.ID)
		if !closed && !cancelled && !superseded && runtime.TurnProves(args.Text) {
			a.loginWorks(agentOf(rec).ID())
		}
	}
	a.limitWait.settleLimitWait(s, limit)
	if finished && !cancelled {
		a.notifyEnd(s, ended)
	}
	s.changed(changeStatus, true)
	if err == nil && !cancelled && !closed {
		a.firstSteps.firstTurnDone(s, turn)
	}
	if edited && rec.Night == "" {
		a.checktime(rec)
	}
	if !finished && !settle && (err != nil || cancelled) {
		a.gateTurnEnded(s, false)
	}
	if finished {
		a.markReview(s)
		a.recordFacts(s, true)
		a.gateTurnEnded(s, !cancelled)
		a.cleanupChild(s)
		a.closeVanishedChildren(s)
		a.handoffAfter(s, cancelled)
		if plan.release != "" && prior != nil {
			a.logReleased(s, *prior, plan.release)
		}
	}
	if held && !stale {
		a.planned(s, *plan, prior, true, ended, cancelled)
	}
	if settle || stale {
		a.finishTurn(s)
	}
	if nextTurn == 0 && !settle && !stale {
		go a.rehookSession(s)
	}
	return nextTurn, nextEpoch, next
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

func (a *app) retryTurn(s *session, rec record, epoch int, err error) (acp.PromptRequest, bool) {
	rpcErr, ok := errors.AsType[*acp.Error](err)
	if !ok || rpcErr.Code != acp.CodeInternal || rec.Night != "" {
		return acp.PromptRequest{}, false
	}
	if f, typed := classifyFailure(err); typed && f.retry != retryInTurn {
		return acp.PromptRequest{}, false
	}
	reason := texts.FirstLine(rpcErr.Message)
	s.notice(retryNotice, reason)
	time.Sleep(retryDelay)
	req := acp.PromptRequest{SessionID: rec.AgentSessionID, Prompt: []acp.ContentBlock{{Type: "text", Text: fmt.Sprintf(retryFormat, reason)}}}
	s.mu.Lock()
	ok = s.epoch == epoch && !s.cancelRequested && !s.rec.closed() && !s.deleted
	if ok {
		s.answered, s.late = false, false
		s.recordLocked(actorClubmate, kindPrompt, promptPayload{PromptRequest: req, Steered: true})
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

func (s *session) attachFailedLocked(epoch int) bool {
	if s.epoch != epoch {
		return true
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
		s.running, s.rec.stop.unconfirmed = false, false
		if s.sending != nil && s.sending.Auto {
			s.sending = nil
		}
		s.requeueSendingLocked()
		s.unqueueMessageLocked("")
		if w := s.rec.LimitWait; w != nil && w.Fired {
			s.rec.LimitWait = nil
		}
		s.recordLocked(actorUser, kindTurnEnd, turnEndPayload{StopReason: acp.StopCancelled})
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
	s.bound = boundTurn{proc: p, epoch: epoch}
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

func (s *session) supersededOnly(err error) bool {
	rpcErr, ok := errors.AsType[*acp.Error](err)
	if !ok || rpcErr.Code != acp.CodeInternal {
		return false
	}
	m := stuckToolsRe.FindStringSubmatch(texts.FirstLine(rpcErr.Message))
	if m == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range strings.SplitSeq(m[1], ", ") {
		if !s.superseded[id] {
			return false
		}
	}
	return true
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

func voiceBlocks(args promptArgs) []acp.ContentBlock {
	if _, assistant := voiceHeard(args.Voice, args.Text); !args.Voice || assistant {
		return nil
	}
	return []acp.ContentBlock{{Type: "text", Text: voiceText}}
}

func promptBlocks(args promptArgs, root string, caps acp.PromptCapabilities) []acp.ContentBlock {
	blocks := []acp.ContentBlock{{Type: "text", Text: args.Text}}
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
				blocks = append(blocks, acp.ContentBlock{Type: "image", Data: att.Data, MimeType: att.MimeType})
			}
			if source {
				blocks = append(blocks, acp.ContentBlock{Type: "resource_link", URI: (&url.URL{Scheme: "file", Path: att.Source}).String(), Name: filepath.Base(att.Source)})
			}
			if !caps.Image && !source {
				blocks = append(blocks, acp.ContentBlock{Type: "text", Text: imageOmitted})
			}
		case "file":
			if caps.EmbeddedContext {
				if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() <= embedLimit {
					if data, err := os.ReadFile(path); err == nil && utf8.Valid(data) {
						blocks = append(blocks, acp.ContentBlock{Type: "resource", Resource: &acp.TextResourceContents{URI: uri, Text: string(data)}})
						continue
					}
				}
			}
			blocks = append(blocks, acp.ContentBlock{Type: "resource_link", URI: uri, Name: filepath.Base(path)})
		case "selection":
			lines := strconv.Itoa(att.StartLine) + "-" + strconv.Itoa(att.EndLine)
			if caps.EmbeddedContext {
				blocks = append(blocks, acp.ContentBlock{Type: "resource", Resource: &acp.TextResourceContents{URI: uri + "#L" + lines, Text: att.Text}})
				continue
			}
			blocks = append(blocks, acp.ContentBlock{Type: "text", Text: path + ":" + lines + "\n```\n" + att.Text + "\n```"})
		case "review", "page":
			blocks = append(blocks, acp.ContentBlock{Type: "text", Text: att.Text})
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
	return name != "" && slices.ContainsFunc(s.commands, func(c acp.AvailableCommand) bool { return c.Name == name })
}

func sendable(blocks []acp.ContentBlock) []acp.ContentBlock {
	return slices.DeleteFunc(slices.Clone(blocks), func(b acp.ContentBlock) bool { return b.Type == "text" && b.Text == "" })
}
