package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/internal/gitrepo"
)

const (
	handoffID      = "handoff"
	handoffOff     = "off"
	handoffLanded  = "landed"
	handoffContext = "context"
	handoffEither  = "either"
	handoffLimit   = 250_000
	handoffAgain   = 30 * time.Second
	handoffTimer   = "handoff:"

	handoffHelp       = "Hands the session off to a fresh one by itself when a turn ends: after it landed into the default branch with no child running, or once its context is over %s"
	handoffNotesHead  = "[Clubmate handoff notes]"
	handoffNotesText  = handoffNotesHead + " When this turn ends Clubmate hands this session off to a fresh one (%s): the new session gets the task, the last prompt and reply before this one, and your reply to this prompt; nothing else of this conversation. Don't start new work. Reply with what it needs that isn't in files it would find by itself: where the state lives (exact paths of the spec, plan, rules or notes, backlog task ids), the children still open and what each waits for, the user's rulings and decisions not written down, and what comes next. Keep it short."
	handoffAutoNote   = "Clubmate handed this session off by itself (%s). Notes the earlier session wrote for you:\n%s\n\nRead the state named above before acting. Start no new work until a prompt, a child or a verdict asks for it."
	handoffNoNotes    = "(it wrote none)"
	handoffTitleTo    = "Handed off to a new session"
	handoffTitleFrom  = "Continues a session handed off by itself"
	handoffTitleStays = "Not handed off, this session goes on"
	handoffStays      = "%s · %s · next try at the first turn end after %s"
	handoffSilent     = "the Factory did not answer"
	handoffWhyContext = "context %dk"
	handoffWhyLanded  = "landed into %s"
)

var handoffChoices = []settingChoice{
	{value: handoffOff, label: "Off"},
	{value: handoffLanded, label: "After landing"},
	{value: handoffContext, label: "Over 250k"},
	{value: handoffEither, label: "Either"},
}

func (a *app) setHandoff(s *session, value string) error {
	if !slices.ContainsFunc(handoffChoices, func(c settingChoice) bool { return c.value == value }) {
		return fmt.Errorf("%w: %s=%s", errUnknownValue, handoffID, value)
	}
	if value == handoffOff {
		value = ""
	}
	s.mu.Lock()
	s.rec.Handoff = value
	if value == "" {
		s.rec.HandoffLanded, s.rec.HandoffNotes = "", ""
	}
	s.mu.Unlock()
	s.changed(changeUpdate, true)
	return nil
}

func defaultHandoff(rec record) string {
	if rec.Run != nil || rec.GateFor != nil || rec.restricted() {
		return ""
	}
	return handoffContext
}

func handoffOn(setting, trigger string) bool {
	return setting == trigger || setting == handoffEither
}

func (a *app) landDone(ctx context.Context, cmd pluginsdk.CommandRun, args landGateArgs) (any, error) {
	res, err := a.landDoneCommand(ctx, cmd, args)
	if err == nil {
		a.landTold(ctx, args)
		a.noteLanded(ctx, args)
		a.publishLanded(ctx, cmd.WorkspaceID, args)
	}
	return res, err
}

func (a *app) noteLanded(ctx context.Context, args landGateArgs) {
	s := a.session(args.Session)
	if s == nil || !handoffOn(s.snapshot().Handoff, handoffLanded) {
		return
	}
	if into, err := gitrepo.DefaultBranch(ctx, repoTop(args.Target)); err != nil || into != args.Into {
		return
	}
	s.mu.Lock()
	s.rec.HandoffLanded = args.Into
	s.mu.Unlock()
	a.saveNow(ctx, s)
}

func handoffWhy(rec record, used, limit int) (string, bool) {
	switch {
	case handoffOn(rec.Handoff, handoffContext) && limit > 0 && used > limit:
		return fmt.Sprintf(handoffWhyContext, used/1000), false
	case handoffOn(rec.Handoff, handoffLanded) && rec.HandoffLanded != "":
		return fmt.Sprintf(handoffWhyLanded, rec.HandoffLanded), true
	}
	return "", false
}

func (s *session) handoffState() (rec record, used, queued, subagents int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.usage != nil {
		used = s.usage.Used
	}
	if s.proc != nil {
		subagents = workingSubagents(s.subagents)
	}
	return s.rec, used, len(s.queue), subagents
}

func (a *app) handoffBlocked(s *session, rec record, queued, subagents int, landing bool) bool {
	if rec.closed() || handoffRefused(rec) != nil || len(a.asides(rec.ID)) > 0 || a.queues.has(rec.ID) {
		return true
	}
	if _, err := os.Stat(rec.Worktree); err != nil {
		return true
	}
	if landing && slices.ContainsFunc(a.children(rec.ID), func(k *session) bool { return turnActive(k.snapshot()) }) {
		return true
	}
	if subagents > 0 && !handoffLoses(rec, queued, 0) {
		a.watchdog.later(handoffTimer+rec.ID, handoffAgain, func() { a.handoffAfter(s, false) })
	}
	return handoffLoses(rec, queued, subagents)
}

func (a *app) handoffAfter(s *session, cancelled bool) {
	if !cancelled && s.snapshot().Handoff != "" {
		go a.autoHandoff(s)
	}
}

func (a *app) autoHandoff(s *session) {
	rec, used, queued, subagents := s.handoffState()
	if rec.Handoff == "" || rec.closed() {
		return
	}
	if rec.HandoffNotes != "" {
		v := s.view(0)
		turn, notes, ok := handoffNotes(v)
		if ok {
			if !a.handoffBlocked(s, rec, queued, subagents, false) {
				a.runAutoHandoff(s, rec.HandoffNotes, withoutTurn(v, turn), notes)
			}
			return
		}
		if !s.takeNotes() {
			return
		}
		s.changed(changeUpdate, true)
	}
	why, landing := handoffWhy(rec, used, a.contextLimit())
	if why == "" || time.Now().Before(rec.pausedUntil()) || a.handoffBlocked(s, rec, queued, subagents, landing) {
		return
	}
	if may, err := mayHandoff(a.host.Own("hand off by itself"), a.host, rec, false, mayHandoffQuick); err != nil || !may.OK {
		logError("ask if a card's session may be handed off", err)
		return
	}
	s.mu.Lock()
	free := !s.running && !s.rec.closed() && s.rec.HandoffNotes == "" && s.rec.Handing == ""
	if free {
		s.rec.HandoffNotes = why
	}
	s.mu.Unlock()
	if !free {
		return
	}
	s.changed(changeUpdate, true)
	if err := a.submit(s, &promptArgs{Text: fmt.Sprintf(handoffNotesText, why)}); err != nil {
		logError("handoff notes", err)
	}
}

func (s *session) takeNotes() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.takeNotesLocked()
}

func (s *session) takeNotesLocked() bool {
	had := s.rec.HandoffNotes != "" && s.rec.Handing == "" && !s.rec.closed()
	if had {
		s.rec.HandoffNotes = ""
	}
	return had
}

func (a *app) runAutoHandoff(s *session, why string, v transcriptView, notes string) {
	rec, turn, _ := s.progress()
	may, err := mayHandoff(a.host.Own("hand off by itself"), a.host, rec, true, envDelay(mayHandoffEnv, mayHandoffFull))
	var next *session
	if err == nil && may.OK {
		rec, _, queued, subagents := s.handoffState()
		if a.handoffBlocked(s, rec, queued, subagents, false) {
			return
		}
		format := handoffAutoNote
		if rec.Card != nil {
			format = cardHandoffNote
		}
		note := fmt.Sprintf(format, why, cmp.Or(strings.TrimSpace(notes), handoffNoNotes))
		ctx, cancel := context.WithTimeout(a.host.Own("hand off by itself"), callTimeout)
		defer cancel()
		next, err = a.handoff(ctx, s, handoffArgs{Session: rec.ID, brief: handoffBrief(v, note, a.chainTask(s), may.Prompt)}, "")
	}
	logError("auto handoff", err)
	if next != nil {
		s.notice(handoffTitleTo, why)
		next.notice(handoffTitleFrom, why)
		return
	}
	a.staysAfterNotes(s, why, turn, err)
}

func (a *app) staysAfterNotes(s *session, why string, turn int, err error) {
	s.mu.Lock()
	s.loadLocked()
	if !s.takeNotesLocked() {
		s.mu.Unlock()
		return
	}
	if err == nil || s.rec.Card == nil || s.turn != turn || s.running || turnActive(s.rec) || len(s.queue) > 0 {
		s.mu.Unlock()
		s.changed(changeUpdate, true)
		return
	}
	now := time.Now()
	s.rec.failed(now)
	reason := strings.TrimSuffix(callText(err), ".")
	if errors.Is(err, context.DeadlineExceeded) {
		reason = handoffSilent
	}
	text := fmt.Sprintf(handoffStays, why, reason, startClock(s.rec.pausedUntil(), now))
	s.recordLocked(actorClubmate, kindUpdate, noticeUpdate{SessionUpdate: acp.UpdateNotice, Title: handoffTitleStays, Description: text})
	s.enqueueLocked(promptArgs{Text: cardGoesOn})
	a.runQueuedLocked(s)
}

func notesTurn(entries []*entry) int {
	for _, en := range slices.Backward(entries) {
		if en.Kind == entryUser && strings.HasPrefix(strings.TrimSpace(en.Text), handoffNotesHead) {
			return en.Turn
		}
	}
	return -1
}

func handoffNotes(v transcriptView) (int, string, bool) {
	turn := notesTurn(v.Entries)
	if turn < 0 {
		return 0, "", false
	}
	var notes string
	for _, en := range v.Entries {
		if en.Kind == entryAgent && en.Turn == turn {
			notes = en.Text
		}
	}
	return turn, notes, true
}

func withoutTurn(v transcriptView, turn int) transcriptView {
	v.Entries = slices.DeleteFunc(slices.Clone(v.Entries), func(en *entry) bool { return en.Turn == turn })
	v.Turns = slices.DeleteFunc(slices.Clone(v.Turns), func(t turnInfo) bool { return t.Turn == turn })
	return v
}
