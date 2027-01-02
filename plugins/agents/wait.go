package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/plugins/agents/harness"
	"clubmate/plugins/internal/agentsapi"
)

const (
	defaultWaitSeconds = 120
	maxWaitSeconds     = 300
	turnReplyLimit     = 4000
)

var errNoWaitSessions = errors.New("sessions is empty")

type waitArgs struct {
	Sessions []string `json:"sessions"`
	Timeout  int      `json:"timeout"`
}

type waitOutput struct {
	Sessions []waitResult `json:"sessions"`
	Message  *waitMessage `json:"message,omitempty"`
}

type waitMessage struct {
	Text        string       `json:"text"`
	Attachments []attachment `json:"attachments,omitempty"`
}

type waitResult struct {
	Session    string          `json:"session"`
	Status     string          `json:"status"`
	Turn       int             `json:"turn"`
	StopReason string          `json:"stopReason,omitempty"`
	Error      string          `json:"error,omitempty"`
	Asks       bool            `json:"asks"`
	Permission *waitPermission `json:"permission,omitempty"`

	Elicitation *waitElicitation `json:"elicitation,omitempty"`
}

type waitPermission struct {
	Request string                     `json:"request"`
	Title   string                     `json:"title"`
	Kind    string                     `json:"kind"`
	Options []harness.PermissionOption `json:"options"`
}

type waiters struct {
	wakeMu sync.Mutex
	woken  chan struct{}
}

func (a *app) wait(ctx context.Context, workspaceID, caller string, args waitArgs) (waitOutput, error) {
	if len(args.Sessions) == 0 {
		return waitOutput{}, errNoWaitSessions
	}
	sessions := make([]*session, 0, len(args.Sessions))
	for _, id := range args.Sessions {
		s, err := a.lookup(workspaceID, id)
		if err != nil {
			return waitOutput{}, err
		}
		sessions = append(sessions, s)
	}
	self := a.session(caller)
	defer a.watchWait(caller, args.Sessions)()
	steers := self.injectedSteers()
	timer := time.NewTimer(waitTimeout(args.Timeout))
	defer timer.Stop()
	expired := false
	var first []waitResult
	for {
		woken := a.statusWake()
		out := make([]waitResult, 0, len(sessions))
		for _, s := range sessions {
			out = append(out, s.waitResult(ctx))
		}
		if first == nil {
			first = out
		}
		msg := self.takeUserPrompts()
		if msg != nil {
			a.saveNow(ctx, self)
		}
		held := self.heldForWait()
		steered := self.injectedSteers() != steers
		if expired || moved(first, out) || msg != nil || held || steered {
			a.observed(caller, out)
			return waitOutput{Sessions: out, Message: msg}, nil
		}
		select {
		case <-woken:
		case <-timer.C:
			expired = true
		case <-ctx.Done():
			return waitOutput{}, ctx.Err()
		}
	}
}

func moved(first, now []waitResult) bool {
	for i, r := range now {
		if r.Status != statusRunning || r.Turn != first[i].Turn {
			return true
		}
	}
	return false
}

func waitTimeout(seconds int) time.Duration {
	if seconds <= 0 {
		seconds = defaultWaitSeconds
	}
	return time.Duration(min(seconds, maxWaitSeconds)) * time.Second
}

func (w *waiters) statusWake() <-chan struct{} {
	w.wakeMu.Lock()
	defer w.wakeMu.Unlock()
	if w.woken == nil {
		w.woken = make(chan struct{})
	}
	return w.woken
}

func (w *waiters) wakeWaiters() {
	w.wakeMu.Lock()
	defer w.wakeMu.Unlock()
	if w.woken != nil {
		close(w.woken)
		w.woken = nil
	}
}

func (s *session) takeUserPrompts() *waitMessage {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	var texts, told, ids, answered []string
	var attachments []attachment
	taken, user := false, false
	var at time.Time
	s.queue = slices.DeleteFunc(s.queue, func(q queuedPrompt) bool {
		if q.Steering || !q.mayRun() || q.From != "" || q.Notice || q.Answers || q.Message != nil || q.Doc != "" || q.AskHold != "" || slices.ContainsFunc(q.Attachments, func(a attachment) bool { return a.Kind == "image" }) {
			return false
		}
		if strings.TrimSpace(q.Text) != "" {
			texts = append(texts, q.Text)
			told = append(told, q.Lead+q.Text)
		}
		attachments = append(attachments, q.Attachments...)
		ids = append(ids, q.ID)
		ids = append(ids, q.Parts...)
		answered = append(answered, q.Answered...)
		taken = true
		at = later(at, q.At)
		user = user || !q.Relayed && userWrote(q.From, q.Text)
		return true
	})
	if user {
		told = append(told, nonEmpty(s.openNoteLocked(answered))...)
	}
	msg := waitMessage{Text: strings.Join(told, "\n\n"), Attachments: attachments}
	if taken {
		blocks := promptBlocks(promptArgs{Text: strings.Join(texts, "\n\n"), Attachments: attachments}, s.rec.Worktree, harness.PromptCaps{})
		s.recordLocked(actorUser, kindPrompt, promptPayload{SentPrompt: harness.SentPrompt{SessionID: s.rec.AgentSessionID, Prompt: blocks}, Steered: true, Queued: ids, Relayed: !user, At: at})
	}
	s.mu.Unlock()
	if !taken {
		return nil
	}
	s.changed(changeUpdate, true)
	return &msg
}

func (s *session) asks() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.asksLocked()
}

func (s *session) asksLocked() bool {
	return !s.running && s.rec.Status == statusDone && s.rec.Asks
}

func (s *session) waitResult(ctx context.Context) waitResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	r := waitResult{Session: s.rec.ID, Status: s.rec.Status, Turn: s.turn, Error: s.rec.Error, Asks: s.asksLocked(), Permission: s.permissionLocked(ctx), Elicitation: s.elicitationLocked()}
	if i := slices.IndexFunc(s.turns, func(t turnInfo) bool { return t.Turn == s.turn }); i >= 0 {
		r.StopReason = s.turns[i].StopReason
	}
	return r
}

func (s *session) permissionLocked(ctx context.Context) *waitPermission {
	for _, en := range s.entries {
		if en.Kind != entryPermission || s.perms[en.ID] == nil {
			continue
		}
		var call toolFields
		_ = json.Unmarshal(en.ToolCall, &call)
		p := &waitPermission{Request: en.ID, Title: call.Title, Kind: call.Kind}
		if !isPick(en) {
			p.Options = en.optionsFor(ctx)
		}
		return p
	}
	return nil
}

func (s *session) turnLocked() agentsapi.Turn {
	return agentsapi.Turn{Workspace: s.rec.Workspace, Session: s.rec.ID, Worktree: s.rec.Worktree, Turn: s.turn, Status: s.rec.Status, Asks: s.asksLocked(), Reply: s.replyLocked(), CronJob: s.rec.CronJob, Trigger: s.rec.Trigger, HandoffFrom: s.rec.HandoffFrom, Served: s.rec.Served}
}

func (s *session) replyLocked() string {
	for i := len(s.entries) - 1; i >= 0; i-- {
		en := s.entries[i]
		if en.Turn != s.turn {
			break
		}
		if en.Kind == entryAgent {
			return clipRunes(strings.TrimSpace(en.Text), turnReplyLimit)
		}
	}
	return ""
}
