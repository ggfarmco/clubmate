package main

import (
	"context"
	"errors"
	"slices"
	"time"

	"clubmate/plugins/agents/internal/docthreads"
	"clubmate/plugins/internal/secretsapi"
)

// How the work on a request about a document ended.
const (
	docDone    = "done"
	docFailed  = "failed"
	docStopped = "stopped"
	docCut     = "cut"
	// docUnsent says that the agent never saw the request.
	docUnsent = "unsent"
)

const (
	docSentKept   = 50
	docCheckLimit = 5 * time.Second
	docCheckTries = 3
	docCutWhy     = "The work on this request stopped before its end."
	docClosedWhy  = "The author’s session was closed."
)

var errDocProcess = errors.New("the agent started again before the request went out")

// docSent is a request about a document that left the queue for the agent. It stays open until the work on it is over, also over the turns
// that Clubmate starts to go on with a turn.
type docSent struct {
	ID   string    `json:"id"`
	Turn int       `json:"turn"`
	At   time.Time `json:"at"`
	End  string    `json:"end,omitempty"`
	Why  string    `json:"why,omitempty"`
	// Told are the undone edits that the text named.
	Told []string `json:"told,omitempty"`
}

// docRun is the way of a request out of the queue. Only the memory has it.
type docRun struct {
	// calls counts the tool calls that began. A check compares it, since a call can change the file.
	calls    int
	prepares bool
	enters   bool
}

// docReady is a request that passed its check. Text is what goes to the agent.
type docReady struct {
	text  string
	told  []string
	stamp uint64
	sha   string
	proc  *agentProc
}

func (q *turnQueueSection) openDoc(id string, turn int, told []string) {
	if id == "" {
		return
	}
	q.dropDoc(id)
	q.DocSent = append(q.DocSent, docSent{ID: id, Turn: turn, At: time.Now().UTC(), Told: told})
	q.DocSent = q.DocSent[max(0, len(q.DocSent)-docSentKept):]
}

// dropDoc forgets that a request went out: it is in the queue again, or nobody knows.
func (q *turnQueueSection) dropDoc(id string) {
	q.DocSent = slices.DeleteFunc(slices.Clone(q.DocSent), func(d docSent) bool { return d.ID == id })
}

// closeDocs ends the work of a turn on its requests, and of the turns before it.
func (q *turnQueueSection) closeDocs(turn int, end, why string) bool {
	return q.changeDocs(func(d *docSent) bool {
		if d.Turn > turn {
			return false
		}
		d.End, d.Why = end, why
		return true
	})
}

// closeAllDocs ends the work on all requests: no turn goes on with them.
func (q *turnQueueSection) closeAllDocs(end, why string) bool {
	return q.changeDocs(func(d *docSent) bool { d.End, d.Why = end, why; return true })
}

func (q *turnQueueSection) changeDocs(do func(d *docSent) bool) bool {
	docs, changed := slices.Clone(q.DocSent), false
	for i := range docs {
		if docs[i].End == "" && do(&docs[i]) {
			changed = true
		}
	}
	q.DocSent = docs
	return changed
}

// turnDocs begins a turn: one that goes on with a turn before it takes over the open requests, and any other ends them.
func (q *turnQueueSection) turnDocs(turn int, continues bool) {
	if continues {
		q.changeDocs(func(d *docSent) bool { d.Turn = turn; return true })
		return
	}
	q.closeAllDocs(docCut, docCutWhy)
}

// unsentDoc keeps why a request did not reach the agent. It does not come back to the queue by itself.
func (q *turnQueueSection) unsentDoc(id, why string) {
	q.openDoc(id, 0, nil)
	q.changeDocs(func(d *docSent) bool {
		if d.ID != id {
			return false
		}
		d.End, d.Why = docUnsent, why
		return true
	})
}

func (q *turnQueueSection) sentDoc(id string) *docSent {
	if i := slices.IndexFunc(q.DocSent, func(d docSent) bool { return d.ID == id }); i >= 0 {
		return &q.DocSent[i]
	}
	return nil
}

// stoppedDoc says that a person stopped this turn while it worked on a request. The record of the turn itself comes a moment later.
func (q *turnQueueSection) stoppedDoc(turn int) bool {
	return turn > 0 && slices.ContainsFunc(q.DocSent, func(d docSent) bool { return d.Turn == turn && d.End == docStopped })
}

func (q *turnQueueSection) callBegan() { q.docs.calls++ }

// follows says that the next message goes as soon as the turn ends. A request about a document does not: it is checked first, so the turn
// before it ends as one with an empty queue.
func (*turnQueueSection) follows(queue []queuedPrompt) bool {
	return len(queue) > 0 && queue[0].Doc == ""
}

// takeDoc removes a request from the queue and from the prompts that may have been sent.
func (q *turnQueueSection) takeDoc(queue []queuedPrompt, doc string) []queuedPrompt {
	is := func(p queuedPrompt) bool { return p.Doc == doc }
	q.Unsure = slices.DeleteFunc(slices.Clone(q.Unsure), is)
	return slices.DeleteFunc(slices.Clone(queue), is)
}

// beforeDocs puts the last prompt before the first request about a document. An answer to the
// agent and what goes on with its last turn go first.
func beforeDocs(queue []queuedPrompt) []queuedPrompt {
	n := len(queue) - 1
	i := slices.IndexFunc(queue[:n], func(p queuedPrompt) bool { return p.Doc != "" })
	if i < 0 {
		return queue
	}
	return slices.Insert(slices.Clone(queue[:n]), i, queue[n])
}

// docCheck is the module that owns the requests, as the queue sees it.
type docCheck interface {
	Giving(ctx context.Context, workspace, id string) docthreads.Ready
	Fresh(id string, stamp uint64) bool
}

// docPrompt takes a request about a document from the queue of a session to its agent. A request goes only after a check that nothing can
// make old: a turn that began could not be taken back.
type docPrompt struct {
	app   *app
	s     *session
	check docCheck
}

// claimLocked starts one preparation for a session. It is false when a request is not first, or when the session cannot take it now.
func (d docPrompt) claimLocked() bool {
	if !d.headLocked() || d.s.rec.docs.prepares {
		return false
	}
	d.s.rec.docs.prepares = true
	return true
}

// start goes on with a request that waited for the end of a turn. After a stop only the one that the person sent to go at once goes.
func (d docPrompt) start(stopped bool) {
	s := d.s
	s.mu.Lock()
	if !d.headLocked() || stopped && !s.queue[0].Now {
		s.mu.Unlock()
		return
	}
	d.app.runQueuedLocked(s)
}

func (d docPrompt) headLocked() bool {
	s := d.s
	return len(s.queue) > 0 && s.queue[0].Doc != "" && s.queue[0].AskHold == "" && !s.running && !s.deleted && !s.rec.closed() && !s.rec.handingOff() && !s.rec.holds() && !s.steeringLocked()
}

func (d docPrompt) momentLocked() docMoment {
	s := d.s
	return docMoment{Turn: s.turn, Epoch: s.epoch, Calls: s.rec.docs.calls}
}

// prepare runs after claimLocked. It does all that takes time while the session is free, and only then the turn begins.
func (d docPrompt) prepare() {
	s := d.s
	for {
		s.mu.Lock()
		if !d.headLocked() {
			s.rec.docs.prepares = false
			if s.running || !s.rec.follows(s.queue) {
				s.mu.Unlock()
				s.changed(changeUpdate, true)
				return
			}
			// The request left, and the message behind it goes.
			d.app.runQueuedLocked(s)
			return
		}
		doc, before := s.queue[0].Doc, d.momentLocked()
		s.mu.Unlock()
		if !d.prepareOne(doc, before) {
			return
		}
	}
}

// prepareOne is false when the preparation is over: the turn began, or the request waits.
func (d docPrompt) prepareOne(doc string, before docMoment) bool {
	s := d.s
	if !d.ask(doc).OK {
		d.refuse(doc)
		return true
	}
	p, err := agentStart{app: d.app, s: s, mode: detachDoc}.attach(d.app.host.Own("start the agent for a request about a document"))
	if err != nil {
		return d.notStarted(doc, before, err)
	}
	ctx, cancel := context.WithTimeout(d.app.host.Own("keep the files before a request about a document"), checkpointLimit)
	sha, err := turnCheckpoint(ctx, s.snapshot(), before.Turn+1)
	cancel()
	logError("checkpoint", err)
	switch d.pass(doc, before, func(now *docMoment) {
		now.Free = d.headLocked() && s.queue[0].Doc == doc
	}) {
	case docRefuse:
		d.refuse(doc)
		return true
	case docGoes:
		s.queue[0].ready.sha, s.queue[0].ready.proc = sha, p
		s.rec.docs.prepares = false
		d.app.runQueuedLocked(s)
		return false
	}
	s.mu.Lock()
	first := d.headLocked() && s.queue[0].Doc == doc
	if first {
		// The document changes all the time. The person can send the queue again.
		s.rec.docs.prepares = false
	}
	s.mu.Unlock()
	s.changed(changeUpdate, true)
	return !first
}

func (d docPrompt) ask(doc string) docthreads.Ready {
	ctx, cancel := context.WithTimeout(d.app.host.Own("check a request about a document"), docCheckLimit)
	defer cancel()
	return d.check.Giving(ctx, d.s.snapshot().Workspace, doc)
}

// pass checks a request and then looks if the session and the document are still as they were. After docGoes the lock of the session is held,
// and the prompt has its text. look adds to the moment what the way of the prompt needs.
func (d docPrompt) pass(doc string, before docMoment, look func(now *docMoment)) docStep {
	s := d.s
	for range docCheckTries {
		ready := d.ask(doc)
		if !ready.OK {
			return docRefuse
		}
		s.mu.Lock()
		now := d.momentLocked()
		look(&now)
		step := docStepOf(before, now, d.check.Fresh(doc, ready.Stamp))
		if step == docGoes {
			i := slices.IndexFunc(s.queue, func(q queuedPrompt) bool { return q.Doc == doc })
			text, names := s.masks.Text(ready.Text)
			s.leakLocked(secretsapi.SurfaceMessage, names)
			s.queue[i].ready = &docReady{text: text, told: ready.Told, stamp: ready.Stamp}
			return docGoes
		}
		s.mu.Unlock()
		if step != docAgain {
			return step
		}
		before = now
	}
	return docStays
}

// refuse takes a request out of the queue that the module took back.
func (d docPrompt) refuse(doc string) {
	s := d.s
	s.mu.Lock()
	s.queue = s.rec.takeDoc(s.queue, doc)
	s.mu.Unlock()
	s.changed(changeUpdate, true)
}

// notStarted ends the way of a request whose agent did not start. The session keeps its state: no turn began. A sign-in keeps the request.
func (d docPrompt) notStarted(doc string, before docMoment, err error) bool {
	s := d.s
	s.mu.Lock()
	signIn := errors.Is(err, errSignIn) || needsSignIn(err)
	switch {
	case s.epoch != before.Epoch:
	case signIn:
		s.rec.waitSignIn(s.rec.Night)
	default:
		s.queue = s.rec.takeDoc(s.queue, doc)
		s.rec.unsentDoc(doc, err.Error())
	}
	if signIn {
		s.rec.docs.prepares = false
	}
	s.mu.Unlock()
	s.changed(changeStatus, true)
	return !signIn
}

// enter checks a request for the turn that runs, between two calls of the agent. After docGoes the prompt is on its way. Else it stays a prompt
// for after the call, or the module took it back.
func (d docPrompt) enter(doc string) docStep {
	s := d.s
	s.mu.Lock()
	if s.rec.docs.enters {
		s.mu.Unlock()
		return docStays
	}
	s.rec.docs.enters = true
	before := d.momentLocked()
	s.mu.Unlock()
	find := func() int { return slices.IndexFunc(s.queue, func(q queuedPrompt) bool { return q.Doc == doc }) }
	step := d.pass(doc, before, func(now *docMoment) {
		i := find()
		now.Free = i >= 0 && s.queue[i].AfterTool && s.steersLocked()
		now.Open = len(s.openCallsLocked()) > 0
	})
	if step == docGoes {
		s.queue[find()].Steering = true
	} else {
		s.mu.Lock()
	}
	s.rec.docs.enters = false
	s.mu.Unlock()
	if step == docRefuse {
		d.refuse(doc)
	}
	return step
}

// stale says that the document changed after the check of a request that is about to go into a turn. The request is then checked again.
func (d docPrompt) stale(id string) bool {
	s := d.s
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.queue, func(q queuedPrompt) bool { return q.ID == id })
	if i < 0 || s.queue[i].ready == nil || d.check.Fresh(s.queue[i].Doc, s.queue[i].ready.stamp) {
		return false
	}
	s.queue[i].ready, s.queue[i].Steering = nil, false
	s.steerAnsweredLocked()
	return true
}

// signedIn goes on with a request that waited for a sign-in and for nothing else.
func (d docPrompt) signedIn() {
	if end := d.s.snapshot().LastEnd; end == nil || !end.Stopped {
		d.start(false)
	}
}

// end closes the requests of a session that does not go on after the start of the plugin.
func (d docPrompt) end(how string) {
	d.s.mu.Lock()
	d.s.rec.closeAllDocs(how, docCutWhy)
	d.s.mu.Unlock()
}

// restore opens the record of a request that the log says went out: the stop came before the record was saved.
func (d docPrompt) restore(stored, queue []queuedPrompt) {
	s := d.s
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range stored {
		if p.Doc != "" && s.rec.sentDoc(p.Doc) == nil && !hasPrompt(queue, p.ID) && !hasPrompt(s.rec.Unsure, p.ID) {
			s.rec.openDoc(p.Doc, s.rec.Turns, nil)
		}
	}
}

// unsentLocked takes a request out of a turn that could not send it.
func (d docPrompt) unsentLocked(why string) {
	s := d.s
	q := s.sending
	if q == nil || q.Doc == "" {
		return
	}
	s.sending = nil
	s.rec.unsentDoc(q.Doc, why)
}

// agentStart attaches the agent of a session with the hooks and the environment that its next prompt needs.
type agentStart struct {
	app  *app
	s    *session
	mode detachMode
}

func (t agentStart) attach(ctx context.Context) (*agentProc, error) {
	p, err := t.app.attach(ctx, t.s)
	if err == nil && (t.app.hookTurn(t.s, t.mode) || t.app.envTurn(t.s, t.mode)) {
		return t.app.attach(ctx, t.s)
	}
	return p, err
}
