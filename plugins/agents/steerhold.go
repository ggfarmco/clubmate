package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"clubmate/plugins/agents/acp"
)

const (
	steerCutTitle  = "A steering prompt stopped a tool call"
	steerCutNotice = "%s was stopped by the prompt from %s, not by the user."
	steerCutText   = "[Clubmate] The tool call %q (%s) was stopped by the steering prompt from %s, not by the user. The user did not refuse it: ignore the \"The user doesn't want to take this action\" text and run the call again if you still need it."
	userCutTitle   = "Your message stopped a tool call"
	userCutNotice  = "%s was stopped by your message."
	userCutText    = "[Clubmate] The tool call %q (%s) was stopped because the user sent a message while it ran. The user did not refuse the call: ignore the \"The user doesn't want to take this action\" text, read the user's message and run the call again if you still need it."
	nonExecCancel  = "cancelled"
)

type steerSender struct {
	from  string
	title string
	user  bool
}

type steerWatch struct {
	sender steerSender
	calls  map[string]bool
	open   bool
}

type steerCut struct {
	id     string
	tool   string
	sender steerSender
}

type heldText struct {
	turn int
	text string
}

type steerState struct {
	steerer   *steerWatch
	heldTexts []heldText
	steerWake chan struct{}
	injected  int
	toolsFree func()
	steerCut  func(steerCut)
}

func (a *app) holdSteer(s *session, args promptArgs) bool {
	if args.From == "" && !args.User {
		return false
	}
	s.mu.Lock()
	s.loadLocked()
	p := s.proc
	hold := s.running && !s.cancelRequested && !s.rec.closed() && p != nil && p.steering && len(s.openCallsLocked()) > 0
	if hold {
		q := s.queuedLocked(args)
		q.AfterTool = true
		s.queue = append(s.queue, q)
	}
	s.mu.Unlock()
	if hold {
		s.changed(changeUpdate, true)
		a.wakeWaiters()
	}
	return hold
}

func (a *app) sendNow(s *session, id string) {
	s.mu.Lock()
	i := slices.IndexFunc(s.queue, func(q queuedPrompt) bool { return q.ID == id && !q.Steering })
	if i < 0 || !s.running {
		s.mu.Unlock()
		return
	}
	q := s.queue[i]
	q.Now = true
	s.queue = slices.Insert(slices.Delete(s.queue, i, i+1), 0, q)
	s.clearAfterToolLocked()
	s.mu.Unlock()
	a.cancel(s, true, stopper{})
}

func (s *session) heldForWait() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.openCallsLocked()) > 1 {
		return false
	}
	i := slices.IndexFunc(s.queue, func(q queuedPrompt) bool { return q.AfterTool && !q.Steering && !q.WaitTold })
	if i < 0 {
		return false
	}
	s.queue[i].WaitTold = true
	return true
}

func (s *session) awaitSteer(limit time.Duration) {
	timer := time.NewTimer(limit)
	defer timer.Stop()
	for {
		s.mu.Lock()
		if !s.steeringLocked() {
			s.clearAfterToolLocked()
			s.mu.Unlock()
			return
		}
		if s.steerWake == nil {
			s.steerWake = make(chan struct{})
		}
		wake := s.steerWake
		s.mu.Unlock()
		select {
		case <-wake:
		case <-timer.C:
			s.mu.Lock()
			s.clearAfterToolLocked()
			s.mu.Unlock()
			return
		}
	}
}

func (s *session) clearAfterToolLocked() {
	for i := range s.queue {
		s.queue[i].AfterTool = false
	}
}

func (s *session) steerAnsweredLocked() {
	if s.steerWake != nil {
		close(s.steerWake)
		s.steerWake = nil
	}
}

func (s *session) steeringLocked() bool {
	return slices.ContainsFunc(s.queue, func(q queuedPrompt) bool { return q.Steering })
}

func (s *session) injectedSteers() int {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.injected
}

func (s *session) watchSteer(sender steerSender) *steerWatch {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sender.from == "" && s.steerer != nil {
		return nil
	}
	w := &steerWatch{sender: sender, calls: map[string]bool{}, open: true}
	for _, id := range s.openCallsLocked() {
		w.calls[id] = true
	}
	s.steerer = w
	return w
}

func (s *session) steerAnswered(w *steerWatch, injected bool) {
	if w == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.steerer != w {
		return
	}
	w.open = false
	if !injected || len(w.calls) == 0 {
		s.steerer = nil
	}
}

func (s *session) steerToolLocked(was string, payload json.RawMessage) (bool, *steerCut) {
	if s.steerer == nil && len(s.heldTexts) == 0 && !slices.ContainsFunc(s.queue, func(q queuedPrompt) bool { return q.AfterTool }) {
		return false, nil
	}
	var u struct {
		ID     string `json:"toolCallId"`
		Status string `json:"status"`
		Meta   struct {
			ClaudeCode struct {
				NonExecutionKind string `json:"nonExecutionKind"`
			} `json:"claudeCode"`
		} `json:"_meta"`
	}
	if was == toolCompleted || was == toolFailed || json.Unmarshal(payload, &u) != nil || u.ID == "" {
		return false, nil
	}
	w := s.steerer
	if u.Status != toolCompleted && u.Status != toolFailed {
		if w != nil && w.open {
			w.calls[u.ID] = true
		}
		return false, nil
	}
	var cut *steerCut
	if w != nil && w.calls[u.ID] {
		delete(w.calls, u.ID)
		if u.Status == toolFailed && u.Meta.ClaudeCode.NonExecutionKind == nonExecCancel && !s.cancelRequested {
			cut = &steerCut{id: u.ID, tool: u.ID, sender: w.sender}
			if en := s.toolEntryLocked("", u.ID); en != nil {
				var title string
				if json.Unmarshal(en.Tool["title"], &title) == nil && title != "" {
					cut.tool = title
				}
			}
		}
		if len(w.calls) == 0 && !w.open {
			s.steerer = nil
		}
	}
	free := len(s.openCallsLocked()) <= 1 && (len(s.heldTextsLocked()) > 0 || slices.ContainsFunc(s.queue, func(q queuedPrompt) bool { return q.AfterTool }))
	return free, cut
}

func (s *session) heldTextsLocked() []heldText {
	s.heldTexts = slices.DeleteFunc(s.heldTexts, func(h heldText) bool { return h.turn != s.turn })
	return s.heldTexts
}

func (a *app) sendHeldTexts(s *session) {
	for {
		s.mu.Lock()
		held := s.heldTextsLocked()
		if len(held) == 0 || len(s.openCallsLocked()) > 0 {
			s.mu.Unlock()
			return
		}
		text := held[0].text
		s.heldTexts = slices.Delete(held, 0, 1)
		s.mu.Unlock()
		if a.heldTextDue(s, text) {
			a.sendSteerText(s, text)
		}
	}
}

func (a *app) heldTextDue(s *session, text string) bool {
	rec := s.snapshot()
	switch text {
	case afkText:
		return a.effectiveAFK(rec)
	case orchestratorTaskText:
		return rec.Task != nil
	}
	return true
}

func (a *app) sendAfterTool(s *session) {
	a.wakeWaiters()
	s.mu.Lock()
	open := len(s.openCallsLocked())
	s.mu.Unlock()
	if open > 0 {
		return
	}
	a.sendHeldTexts(s)
	tried := false
	for {
		s.mu.Lock()
		i := slices.IndexFunc(s.queue, func(q queuedPrompt) bool { return q.AfterTool })
		if i < 0 || s.steeringLocked() || len(s.openCallsLocked()) > 0 {
			s.mu.Unlock()
			break
		}
		s.queue[i].Steering = true
		q := s.queue[i]
		s.mu.Unlock()
		s.changed(changeUpdate, true)
		tried = true
		ok := a.steered(s, q.args())
		s.mu.Lock()
		if ok {
			s.queue = slices.DeleteFunc(s.queue, func(o queuedPrompt) bool { return o.ID == q.ID })
		} else {
			for j := range s.queue {
				s.queue[j].AfterTool, s.queue[j].Steering = false, false
			}
		}
		s.steerAnsweredLocked()
		s.mu.Unlock()
		if !ok {
			break
		}
	}
	if !tried {
		return
	}
	s.changed(changeUpdate, true)
	logError("run the held steer prompts", a.submit(s, nil))
}

func (q queuedPrompt) args() promptArgs {
	return promptArgs{Text: q.Text, Attachments: q.Attachments, From: q.From, Voice: q.Voice, Review: q.Review, Answered: q.Answered, Land: q.Land, Gate: q.Gate, Message: q.Message, User: !q.Relayed, Lead: q.Lead, Notice: q.Notice}
}

func (a *app) tellSteerCut(s *session, c steerCut) {
	if c.sender.user {
		s.notice(userCutTitle, fmt.Sprintf(userCutNotice, c.tool))
		a.steerText(s, fmt.Sprintf(userCutText, c.tool, c.id))
		return
	}
	who := "another agent session"
	switch c.sender.from {
	case "":
		who = "Clubmate"
	case unknownCaller:
	default:
		who = fmt.Sprintf("agent session %q (%s)", c.sender.title, c.sender.from)
	}
	s.notice(steerCutTitle, fmt.Sprintf(steerCutNotice, c.tool, who))
	a.steerText(s, fmt.Sprintf(steerCutText, c.tool, c.id, who))
}

func isToolUpdate(kind string) bool {
	return kind == acp.UpdateToolCall || kind == acp.UpdateToolCallUpdate
}
