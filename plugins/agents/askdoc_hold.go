package main

import (
	"crypto/rand"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	askHoldEnv     = "CLUBMATE_ASKDOC_HOLD_MS"
	askHoldDefault = 5 * time.Second
	askHoldLeft    = 2 * time.Second
	askNoticeShown = 4 * time.Second
)

var askHold = askHoldDefault

func askHoldFromEnv() time.Duration {
	ms, err := strconv.Atoi(os.Getenv(askHoldEnv))
	if err != nil || ms < 0 {
		return askHoldDefault
	}
	return time.Duration(ms) * time.Millisecond
}

type askHoldTimers struct {
	mu   sync.Mutex
	runs map[string]chan struct{}
}

type askSessionUI struct {
	Draft  *askDraftView
	Notice *askNoticeView
	At     time.Time
	Seen   map[string]bool
}

func askHoldKey(sid, request string) string {
	return sid + "/" + request
}

func askRearmAt(until, now time.Time) time.Time {
	if least := now.Add(askHoldLeft); until.Before(least) {
		return least
	}
	return until
}

func (a *app) askArm(s *session, request string, until time.Time) {
	rec := s.snapshot()
	k := askHoldKey(rec.ID, request)
	stop := make(chan struct{})
	a.askHolds.mu.Lock()
	if a.askHolds.runs == nil {
		a.askHolds.runs = map[string]chan struct{}{}
	}
	if old := a.askHolds.runs[k]; old != nil {
		close(old)
	}
	a.askHolds.runs[k] = stop
	a.askHolds.mu.Unlock()
	go a.askHoldLoop(s, rec.Workspace, request, until, stop)
}

func (a *app) askDisarm(sid, request string, stop chan struct{}) bool {
	k := askHoldKey(sid, request)
	a.askHolds.mu.Lock()
	defer a.askHolds.mu.Unlock()
	run := a.askHolds.runs[k]
	if run == nil || stop != nil && run != stop {
		return false
	}
	delete(a.askHolds.runs, k)
	if stop == nil {
		close(run)
	}
	return true
}

func (a *app) askHoldLoop(s *session, workspace, request string, until time.Time, stop chan struct{}) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	end := time.NewTimer(time.Until(until))
	defer end.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			a.kick(workspace)
		case <-end.C:
			if a.askDisarm(s.snapshot().ID, request, stop) {
				_ = a.askRelease(s, request)
				a.kick(workspace)
			}
			return
		}
	}
}

func (a *app) askRearm(s *session) {
	s.mu.Lock()
	s.loadLocked()
	var held []*askDocState
	for _, d := range s.askDocs {
		if d.held() {
			held = append(held, d.clone())
		}
	}
	s.mu.Unlock()
	now := time.Now()
	for _, d := range held {
		a.askArm(s, d.Request, askRearmAt(d.HoldUntil, now))
	}
}

func (a *app) askSend(s *session, request string) error {
	s.mu.Lock()
	s.loadLocked()
	_, d := s.askDocFor(request)
	if d == nil {
		s.mu.Unlock()
		return errAskNoDoc
	}
	if !d.waits() {
		s.mu.Unlock()
		return errAskClosed
	}
	if left := d.open(); len(left) > 0 {
		s.mu.Unlock()
		return fmt.Errorf("%w: %s", errAskOpen, askOpenNames(left))
	}
	if s.rec.closed() {
		s.mu.Unlock()
		return errClosed
	}
	prompt := askAnswerPrompt(d)
	if d.ChangeOf != "" {
		_, base := s.askDocFor(d.Base)
		if base == nil || askChangeCount(base, d) == 0 {
			s.mu.Unlock()
			return errAskSame
		}
		prompt = askChangePrompt(base, d)
	}
	until := time.Now().Add(askHold).Truncate(time.Millisecond)
	s.recordLocked(actorUser, kindAskClosed, askClosed{Request: request, State: askHeld, Prompt: prompt, HoldUntil: until})
	s.mu.Unlock()
	s.changed(changeStatus, true)
	a.askArm(s, request, until)
	return nil
}

func (a *app) askRelease(s *session, request string) error {
	a.masks.wait()
	s.mu.Lock()
	s.loadLocked()
	_, d := s.askDocFor(request)
	if d == nil || !d.held() {
		s.mu.Unlock()
		return errAskNotHeld
	}
	if s.rec.closed() {
		s.recordLocked(actorUser, kindAskClosed, askClosed{Request: request, State: askCancelled})
		s.mu.Unlock()
		s.changed(changeStatus, true)
		return errClosed
	}
	prompt := d.Prompt
	s.recordLocked(actorUser, kindAskClosed, askClosed{Request: request, State: askAnswered, Prompt: prompt})
	answers := s.queuedLocked(promptArgs{Text: prompt, User: true})
	at := slices.IndexFunc(s.queue, func(q queuedPrompt) bool { return q.AskHold == request })
	for i := range s.queue {
		if s.queue[i].AskHold == request {
			s.queue[i].AskHold = ""
		}
	}
	if at < 0 {
		at = len(s.queue)
	}
	s.queue = slices.Insert(slices.Clone(s.queue), at, answers)
	running := s.running
	if running {
		s.mu.Unlock()
	} else {
		a.runQueuedLocked(s)
	}
	a.resetRounds(s, time.Time{})
	s.changed(changeStatus, true)
	if running {
		a.wakeWaiters()
	}
	return nil
}

func (a *app) askSendNow(s *session, request string) error {
	if !a.askDisarm(s.snapshot().ID, request, nil) {
		if d, err := s.askSnapshot(request); err != nil || !d.held() {
			return errAskNotHeld
		}
	}
	return a.askRelease(s, request)
}

func (a *app) askUndo(s *session, request string) error {
	s.mu.Lock()
	s.loadLocked()
	_, d := s.askDocFor(request)
	if d == nil || !d.held() {
		s.mu.Unlock()
		return errAskNotHeld
	}
	a.askDisarm(s.rec.ID, request, nil)
	s.recordLocked(actorUser, kindAskClosed, askClosed{Request: request, State: askWaiting})
	var texts []string
	s.queue = slices.DeleteFunc(slices.Clone(s.queue), func(q queuedPrompt) bool {
		if q.AskHold != request {
			return false
		}
		if strings.TrimSpace(q.Text) != "" {
			texts = append(texts, q.Text)
		}
		return true
	})
	now := time.Now()
	ui := s.askUILocked()
	ui.Notice = &askNoticeView{ID: rand.Text(), Text: askUndoneText, Request: request}
	ui.At = now
	draft := strings.Join(texts, "\n\n")
	if draft != "" {
		ui.Draft = &askDraftView{Request: request, Text: draft, ID: rand.Text()}
	}
	s.mu.Unlock()
	if draft != "" {
		s.setDraft(draft)
	}
	s.changed(changeStatus, true)
	time.AfterFunc(askNoticeShown, func() { a.kick(s.snapshot().Workspace) })
	return nil
}

func (s *session) askUILocked() *askSessionUI {
	if s.askUI == nil {
		s.askUI = &askSessionUI{Seen: map[string]bool{}}
	}
	return s.askUI
}

func (s *session) askUIView() askSessionUI {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.askUI == nil {
		return askSessionUI{}
	}
	ui := *s.askUI
	ui.Seen = maps.Clone(s.askUI.Seen)
	return ui
}

func (a *app) askReject(s *session, request string) error {
	s.mu.Lock()
	s.loadLocked()
	_, d := s.askDocFor(request)
	switch {
	case d == nil:
		s.mu.Unlock()
		return errAskNoDoc
	case !d.waits():
		s.mu.Unlock()
		return errAskClosed
	case d.ChangeOf != "":
		s.mu.Unlock()
		return errAskNoChange
	}
	s.recordLocked(actorUser, kindAskClosed, askClosed{Request: request, State: askRejected})
	s.mu.Unlock()
	s.changed(changeStatus, true)
	return nil
}

func (a *app) askReopen(s *session, request string) error {
	s.mu.Lock()
	s.loadLocked()
	_, d := s.askDocFor(request)
	if d == nil || d.State != askRejected {
		s.mu.Unlock()
		return errAskNoReject
	}
	s.recordLocked(actorUser, kindAskClosed, askClosed{Request: request, State: askWaiting})
	s.mu.Unlock()
	s.changed(changeStatus, true)
	return nil
}

func (s *session) askTakeRejectLocked(text string) (string, bool) {
	for _, d := range s.askDocs {
		if d.State != askRejected {
			continue
		}
		lead := askRejectLead(d)
		s.recordLocked(actorUser, kindAskClosed, askClosed{Request: d.Request, State: askDismissed, Prompt: lead + text, Reason: strings.TrimSpace(text)})
		return lead, true
	}
	return "", false
}

func (s *session) askHeldLocked() string {
	for _, d := range s.askDocs {
		if d.held() {
			return d.Request
		}
	}
	return ""
}

func (a *app) askIntercept(s *session, args *promptArgs) {
	if !args.User || args.Queued || args.From != "" || args.Review != nil || strings.TrimSpace(args.Text) == "" {
		return
	}
	s.mu.Lock()
	s.loadLocked()
	if held := s.askHeldLocked(); held != "" {
		args.Queued, args.AskHold = true, held
		s.mu.Unlock()
		return
	}
	lead, ok := s.askTakeRejectLocked(args.Text)
	s.mu.Unlock()
	if ok {
		args.Lead = lead
		s.changed(changeStatus, true)
	}
}

func (s *session) askCanChangeLocked(d *askDocState) bool {
	return !s.rec.closed() && s.rec.HandoffTo == "" && askChangeable(d, s.askDocs)
}

func (s *session) askLatestLocked(d *askDocState) *askDocState {
	base := d
	for _, o := range s.askDocs {
		if o.ChangeOf == d.Request && o.State == askAnswered {
			base = o
		}
	}
	return base
}

func (a *app) askChange(s *session, request string) (string, error) {
	s.mu.Lock()
	s.loadLocked()
	_, d := s.askDocFor(request)
	if d == nil {
		s.mu.Unlock()
		return "", errAskNoDoc
	}
	if !s.askCanChangeLocked(d) {
		s.mu.Unlock()
		return "", errAskNoChange
	}
	if i := slices.IndexFunc(s.askDocs, func(o *askDocState) bool { return o.ChangeOf == request && (o.waits() || o.held()) }); i >= 0 {
		open := s.askDocs[i].Request
		s.mu.Unlock()
		return open, nil
	}
	base := s.askLatestLocked(d)
	p := askDocPayload{
		Request: askRequestPrefix + strconv.Itoa(len(s.askDocs)+1), Title: d.Title, Path: d.Path, Doc: d.Doc, ChangeOf: request,
		Carry: &askCarry{From: []string{base.Request}, Answers: maps.Clone(base.Answers), Comments: slices.Clone(base.Comments), DocNote: base.DocNote},
	}
	s.recordLocked(actorUser, kindAskDoc, p)
	s.mu.Unlock()
	s.changed(changeStatus, true)
	return p.Request, nil
}

func (a *app) askCancelChange(s *session, request string) error {
	s.mu.Lock()
	s.loadLocked()
	_, d := s.askDocFor(request)
	if d == nil || d.ChangeOf == "" || !d.waits() {
		s.mu.Unlock()
		return errAskNoChange
	}
	s.recordLocked(actorUser, kindAskClosed, askClosed{Request: request, State: askCancelled})
	s.mu.Unlock()
	s.changed(changeStatus, true)
	return nil
}

func (s *session) askSentSeen(request string) {
	s.mu.Lock()
	s.askUILocked().Seen[request] = true
	s.mu.Unlock()
	s.changed(changeUpdate, true)
}
