package main

import (
	"context"
	"errors"
	"slices"
	"time"

	"clubmate/plugins/agents/harness"
)

const cutCheckLimit = 15 * time.Second

var errNoPromptFinder = errors.New("this agent does not tell which prompts a thread has")

// continueCutOff lets the sessions go on whose turn the stop of the plugin cut short.
func (a *app) continueCutOff(cut map[*session]string) {
	for s, text := range cut {
		go cutTurn{app: a, s: s}.goOn(text)
	}
}

// cutTurn is a turn that the stop of the plugin cut short. The session keeps its prompt in unanswered while checks is on.
type cutTurn struct {
	app *app
	s   *session
}

func (c cutTurn) goOn(text string) {
	s := c.s
	again := func(s *session, args promptArgs) { s.requeueLocked(args) }
	switch q := c.prompt(); {
	case q == nil:
	case c.lost(*q):
		text, again = "", func(*session, promptArgs) { c.recallLocked() }
	default:
		again = func(s *session, args promptArgs) {
			if c.checkedLocked() != nil {
				s.requeueLocked(args)
			}
		}
	}
	if !c.app.runIdle(s, promptArgs{Text: text, Continues: true}, again) {
		c.s.mu.Lock()
		closed := !s.running && s.rec.closeAllDocs(docCut, docCutWhy)
		c.s.mu.Unlock()
		if closed {
			s.changed(changeStatus, true)
		}
	}
	c.drop()
}

// lost says that the agent surely does not have the prompt that the stop cut short, so it goes once more.
func (c cutTurn) lost(q queuedPrompt) bool {
	rec := c.s.snapshot()
	known := threadUnknown
	if q.Route == routeDirect {
		known = c.threadKnows(rec, q.ID)
	}
	switch known {
	case threadHasPrompt:
		return false
	case threadLacksPrompt:
		return true
	}
	if _, err := c.app.attach(c.app.host.Own("start the agent of a session"), c.s); !threadGone(rec.Agent, err) {
		return false
	}
	return c.startsOver()
}

// threadKnows asks an agent with no session, so the thread stays closed.
func (c cutTurn) threadKnows(rec record, prompt string) threadKnows {
	ctx, cancel := context.WithTimeout(c.app.host.Own("look for a prompt in a thread"), cutCheckLimit)
	defer cancel()
	var has bool
	err := c.app.codexService.Use(ctx, func(ctx context.Context, conn harness.Conn) error {
		f, ok := conn.(harness.PromptFinder)
		if !ok {
			return errNoPromptFinder
		}
		var err error
		has, err = f.HasPrompt(ctx, rec.AgentSessionID, prompt)
		return err
	})
	if err != nil && !threadGone(rec.Agent, err) {
		logError("look for a prompt in a thread", err)
	}
	return knowsOf(has, err)
}

// check holds the queue until goOn knows what became of the prompt. The session runs for the user, and a second stop finds it so.
func (c cutTurn) check(q *queuedPrompt) {
	if q == nil {
		return
	}
	s := c.s
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rec.unanswered, s.rec.checks = q, true
	s.setStatusLocked(statusRunning, "")
}

func (c cutTurn) prompt() *queuedPrompt {
	c.s.mu.RLock()
	defer c.s.mu.RUnlock()
	if !c.s.rec.checks {
		return nil
	}
	return c.s.rec.unanswered
}

func (c cutTurn) drop() {
	c.s.mu.Lock()
	tell := c.dropLocked()
	c.s.mu.Unlock()
	tell()
}

// dropLocked ends the check when nothing goes on: the user stopped it, or the session is closed. The caller tells of it after the lock.
func (c cutTurn) dropLocked() (tell func()) {
	s := c.s
	if c.checkedLocked() == nil {
		return func() {}
	}
	if !s.rec.closed() {
		s.setStatusLocked(statusIdle, "")
		s.rec.closeAllDocs(docCut, docCutWhy)
	}
	return func() { s.changed(changeStatus, true) }
}

// checkedLocked ends the check and gives its prompt, or nil when no check runs.
func (c cutTurn) checkedLocked() *queuedPrompt {
	q := c.s.rec.unanswered
	if !c.s.rec.checks {
		return nil
	}
	c.s.rec.unanswered, c.s.rec.checks = nil, false
	return q
}

// startsOver says that a new thread loses nothing: the prompt that was cut short is all that the session ever sent.
func (c cutTurn) startsOver() bool {
	defer c.s.lockLoaded()()
	prompts := 0
	for _, en := range c.s.entries {
		if en.Kind == entryUser {
			prompts++
		}
	}
	return mayStartOver(c.s.rec, prompts)
}

// recallLocked puts the prompt that the agent does not have at the head of the queue, with its id and its attachments.
func (c cutTurn) recallLocked() {
	q := c.checkedLocked()
	if q == nil {
		return
	}
	s := c.s
	s.recordLocked(actorClubmate, kindUnsent, unsentPayload{Prompt: q.ID})
	back := *q
	back.Sending, back.ready = false, nil
	s.rec.dropDoc(back.Doc)
	s.queue = slices.Insert(s.queue, 0, back)
}

// routeSending keeps with a prompt how it goes to the agent, before it goes.
func (r *turnRun) routeSending(route string) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	if r.s.epoch == r.epoch && r.s.sending != nil {
		r.s.sending.Route = route
	}
}

// spoke forgets the prompt that waited for the first sign of the agent.
func (q *turnQueueSection) spoke() { q.unanswered = nil }

func (r *turnRun) agentSpoke() {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	r.s.rec.spoke()
}
