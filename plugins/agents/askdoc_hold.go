package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/askdoc"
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

// Install or remove the timer while holding the session lock. An old
// timer must never release the next hold after Undo and a second Send.
func (a *app) askArmLocked(s *session, request string, until time.Time) {
	rec := s.rec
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
			_ = a.askRelease(s, request, "", stop)
			a.kick(workspace)
			return
		}
	}
}

func (a *app) askRearm(s *session) {
	s.mu.Lock()
	s.loadLocked()
	// The event log and session record are separate files. If the
	// process stopped between reopening a document and saving the queue,
	// the held messages still belong to the composer.
	recovered := false
	now := time.Now()
	for _, d := range s.askDocs {
		if d.Held() {
			a.askArmLocked(s, d.Request, askRearmAt(d.HoldUntil, now))
		} else if d.Waits() && s.returnHeldLocked(d.Request, "") {
			recovered = true
		}
	}
	s.mu.Unlock()
	if recovered {
		s.changed(changeStatus, true)
	}
}

func (a *app) holdAnswers(ctx context.Context, s *session, request, key string) error {
	s.mu.Lock()
	s.loadLocked()
	_, d := s.askDocs.Find(request)
	if d == nil {
		s.mu.Unlock()
		return errAskNoDoc
	}
	if d.Applied[key] {
		s.mu.Unlock()
		return nil
	}
	if !d.Waits() {
		s.mu.Unlock()
		return askdoc.ErrClosed
	}
	if left := d.Open(); len(left) > 0 {
		s.mu.Unlock()
		return fmt.Errorf("%w: %s", errAskOpen, askOpenNames(left))
	}
	if s.rec.closed() {
		s.mu.Unlock()
		return errClosed
	}
	prompt := askAnswerPrompt(d)
	if d.ChangeOf != "" {
		if err := pluginsdk.NeedsKey(pluginsdk.AskedBy(ctx), doingChange); err != nil {
			s.mu.Unlock()
			return err
		}
		_, base := s.askDocs.Find(d.Base)
		if base == nil || askChangeCount(base, d) == 0 {
			s.mu.Unlock()
			return errAskSame
		}
		prompt = askChangePrompt(base, d)
	}
	until := time.Now().Add(askHold).Truncate(time.Millisecond)
	s.recordLocked(actorUser, kindAskClosed, askdoc.Closed{ID: key, Request: request, State: askdoc.Held, Prompt: prompt, HoldUntil: until, Person: pluginsdk.AskedBy(ctx)})
	a.askArmLocked(s, request, until)
	s.mu.Unlock()
	s.changed(changeStatus, true)
	return nil
}

func (a *app) askRelease(s *session, request, key string, timer chan struct{}) error {
	a.masks.Wait()
	s.mu.Lock()
	s.loadLocked()
	_, d := s.askDocs.Find(request)
	if d != nil && d.Applied[key] {
		s.mu.Unlock()
		return nil
	}
	if d == nil || !d.Held() || !a.askDisarm(s.rec.ID, request, timer) && timer != nil {
		s.mu.Unlock()
		return errAskNotHeld
	}
	if s.rec.closed() && !s.rec.handingOff() {
		s.recordLocked(actorUser, kindAskClosed, askdoc.Closed{Request: request, State: askdoc.Cancelled})
		s.mu.Unlock()
		s.changed(changeStatus, true)
		return errClosed
	}
	prompt := d.Prompt
	s.recordLocked(actorUser, kindAskClosed, askdoc.Closed{ID: key, Request: request, State: askdoc.Answered, Prompt: prompt})
	answers := s.queuedLocked(promptArgs{ID: d.AnswerID, Text: prompt, User: true, By: d.Person, Keyless: d.Person != "" && d.ChangeOf == ""})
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

func (a *app) askUndo(ctx context.Context, s *session, request, device, key string) error {
	s.mu.Lock()
	s.loadLocked()
	_, d := s.askDocs.Find(request)
	if d != nil && d.Applied[key] {
		s.mu.Unlock()
		return nil
	}
	if d == nil || !d.Held() {
		s.mu.Unlock()
		return errAskNotHeld
	}
	a.askDisarm(s.rec.ID, request, nil)
	s.recordLocked(actorUser, kindAskClosed, askdoc.Closed{ID: key, Request: request, State: askdoc.Waiting})
	s.returnHeldLocked(request, device)
	now := time.Now()
	ui := s.askUILocked()
	ui.Notice = &askNoticeView{ID: rand.Text(), Text: d.Named(askUndoneText), Request: request}
	ui.At = now
	s.mu.Unlock()
	err := a.notes.save(ctx, s)
	s.changed(changeStatus, true)
	if err != nil {
		return err
	}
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
	_, d := s.askDocs.Find(request)
	switch {
	case d == nil:
		s.mu.Unlock()
		return errAskNoDoc
	case !d.Waits():
		s.mu.Unlock()
		return askdoc.ErrClosed
	case d.ChangeOf != "":
		s.mu.Unlock()
		return errAskNoChange
	}
	s.recordLocked(actorUser, kindAskClosed, askdoc.Closed{Request: request, State: askdoc.Rejected})
	s.mu.Unlock()
	s.changed(changeStatus, true)
	return nil
}

func (a *app) askReopen(s *session, request string) error {
	s.mu.Lock()
	s.loadLocked()
	_, d := s.askDocs.Find(request)
	if d == nil || d.State != askdoc.Rejected {
		s.mu.Unlock()
		return errAskNoReject
	}
	s.recordLocked(actorUser, kindAskClosed, askdoc.Closed{Request: request, State: askdoc.Waiting})
	s.mu.Unlock()
	s.changed(changeStatus, true)
	return nil
}

func (s *session) askTakeRejectLocked(text string) (string, bool) {
	for _, d := range s.askDocs {
		if d.State != askdoc.Rejected {
			continue
		}
		lead := askRejectLead(d)
		s.recordLocked(actorUser, kindAskClosed, askdoc.Closed{Request: d.Request, State: askdoc.Dismissed, Prompt: lead + text, Reason: strings.TrimSpace(text)})
		return lead, true
	}
	return "", false
}

func (a *app) askIntercept(s *session, args *promptArgs) {
	if !args.User || args.Queued || args.From != "" || args.Review != nil || args.Doc != "" || strings.TrimSpace(args.Text) == "" {
		return
	}
	s.mu.Lock()
	s.loadLocked()
	if held, ok := s.askDocs.Held(); ok {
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
	return !s.rec.closed() && s.rec.HandoffTo == "" && s.askDocs.Changeable(d)
}

// askChange starts a turn that nobody asked for, so it needs the team key as a message does.
func (a *app) askChange(ctx context.Context, s *session, request string) (string, error) {
	if err := pluginsdk.NeedsKey(pluginsdk.AskedBy(ctx), doingChange); err != nil {
		return "", err
	}
	s.mu.Lock()
	s.loadLocked()
	_, d := s.askDocs.Find(request)
	if d == nil {
		s.mu.Unlock()
		return "", errAskNoDoc
	}
	if !s.askCanChangeLocked(d) {
		s.mu.Unlock()
		return "", errAskNoChange
	}
	if i := slices.IndexFunc(s.askDocs, func(o *askDocState) bool { return o.ChangeOf == request && (o.Waits() || o.Held()) }); i >= 0 {
		open := s.askDocs[i].Request
		s.mu.Unlock()
		return open, nil
	}
	base := s.askDocs.Latest(d)
	p := askdoc.Payload{
		Request: s.askDocs.NextRequest(), Title: d.Title, Path: d.Path, Doc: d.Doc, ChangeOf: request,
		Carry: &askdoc.Carry{From: []string{base.Request}, Answers: maps.Clone(base.Answers), Comments: slices.Clone(base.Comments), DocNote: base.DocNote},
	}
	s.recordLocked(actorUser, kindAskDoc, p)
	s.mu.Unlock()
	s.changed(changeStatus, true)
	return p.Request, nil
}

func (a *app) askCancelChange(s *session, request string) error {
	s.mu.Lock()
	s.loadLocked()
	_, d := s.askDocs.Find(request)
	if d == nil || d.ChangeOf == "" || !d.Waits() {
		s.mu.Unlock()
		return errAskNoChange
	}
	s.recordLocked(actorUser, kindAskClosed, askdoc.Closed{Request: request, State: askdoc.Cancelled})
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

func (s *session) returnHeldLocked(request, device string) bool {
	if !slices.ContainsFunc(s.queue, func(q queuedPrompt) bool { return q.AskHold == request }) {
		return false
	}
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
	draft := strings.Join(texts, "\n\n")
	if draft != "" {
		s.rec.giveBack(sdui.Returned{Text: draft, Device: device})
	}
	return true
}
