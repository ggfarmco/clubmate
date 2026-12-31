package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/secretsapi"
)

const (
	needsOn  = "on"
	needsOff = "off"

	noReplyClear = "clear"
	noReplyBack  = "back"

	actNoReply     = "noReply"
	actNoReplyBack = "noReplyBack"
	noReplyIcon    = "bell.slash"
	needBackIcon   = "bell"
	noReplyLabel   = "No Reply Needed"
	noReplyHelp    = "No reply needed: take it out of Needs you"
	needBackLabel  = "Put Back in Needs You"
)

var (
	errNeedsAgent  = errors.New("only an agent session sets its own Needs you")
	errNeedsState  = errors.New("state is on or off")
	errNeedsAsk    = fmt.Errorf("on needs ask: one sentence of at most %d characters that says what the user must answer or do", summaryRunes)
	errNeedsNoAsk  = errors.New("off takes no ask")
	errNoReplyUser = errors.New("only the user takes a session out of Needs you")
	errNoReplyNone = errors.New("this session has no question that can be put aside: answer what waits on its card")
	errNoReplyBack = errors.New("this session was not taken out of Needs you")
	errNeedsCard   = errors.New("a card's session waits for the user through its card: ask with your question tool")
)

type needsYouArgs struct {
	State string `json:"state"`
	Ask   string `json:"ask"`
}

type noReplyArgs struct {
	Session string `json:"session"`
	Back    bool   `json:"back"`
}

type needsYouResult struct {
	NeedsYou bool `json:"needsYou"`
}

func (n needsYouArgs) check() error {
	switch ask := strings.TrimSpace(n.Ask); {
	case n.State != needsOn && n.State != needsOff:
		return errNeedsState
	case n.State == needsOn && (ask == "" || utf8.RuneCountInString(ask) > summaryRunes):
		return errNeedsAsk
	case n.State == needsOff && ask != "":
		return errNeedsNoAsk
	}
	return nil
}

func (a *app) needsYouCommand(ctx context.Context, cmd pluginsdk.CommandRun, args needsYouArgs) (any, error) {
	if !cmd.Agent {
		return nil, errNeedsAgent
	}
	s, err := a.openTarget(cmd, "")
	if err != nil {
		return nil, err
	}
	if err := args.check(); err != nil {
		return nil, err
	}
	on, ask := args.State == needsOn, oneLine(args.Ask)
	var waits bool
	err = a.changeNeed(ctx, s, func(r *record, turn int) error {
		switch {
		case r.closed():
			return errClosed
		case r.Card != nil:
			return errNeedsCard
		}
		masked, names := s.masks.Text(ask)
		s.leakLocked(secretsapi.SurfaceTranscript, names)
		r.AskVerdict = &asking.Verdict{Turn: turn, Ask: masked, By: asking.ByAgent}
		if on {
			r.raiseDocs()
		} else {
			r.parkDocs()
		}
		then := *r
		then.Status, then.Asks = statusDone, on
		waits = needsYou(then)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return needsYouResult{NeedsYou: waits}, nil
}

func (a *app) changeNeed(ctx context.Context, s *session, change func(r *record, turn int) error) error {
	s.mu.Lock()
	s.loadLocked()
	err := change(&s.rec, s.turn)
	if err == nil && s.rec.Status == statusDone {
		s.askAtEndLocked()
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	a.notes.persist(ctx, s)
	s.changed(changeStatus, true)
	return nil
}

func noReplyWay(r record) string {
	switch {
	case r.closed() || r.Card != nil || r.isAside() || !r.AskHoldUntil.IsZero():
		return ""
	case needsYou(r):
		r.dropQuestion()
		r.parkDocs()
		if needsYou(r) {
			return ""
		}
		return noReplyClear
	case r.AskVerdict != nil && r.AskVerdict.By == asking.ByUser && r.turnEnded():
		return noReplyBack
	}
	return ""
}

func (r *record) dropVerdict() {
	r.AskVerdict, r.EndWords = nil, asking.EndWords{}
}

func (r *record) clearNeed(turn int) {
	v := &asking.Verdict{Turn: turn, By: asking.ByUser}
	if was := r.AskVerdict; was != nil && was.Turn == turn {
		v.Was = &asking.Said{Ask: was.Ask, By: was.By}
	}
	v.Docs = slices.DeleteFunc(slices.Clone(r.AskDocs), func(doc string) bool { return slices.Contains(r.ParkedDocs, doc) })
	r.AskVerdict, r.EndWords.Text = v, ""
	r.parkDocs()
}

func (r *record) bringNeedBack() {
	v := r.AskVerdict
	r.AskVerdict = nil
	if v.Was != nil {
		r.AskVerdict = &asking.Verdict{Turn: v.Turn, Ask: v.Was.Ask, By: v.Was.By}
	}
	r.ParkedDocs = slices.DeleteFunc(slices.Clone(r.ParkedDocs), func(doc string) bool { return slices.Contains(v.Docs, doc) })
}

func (a *app) noReplyCommand(ctx context.Context, cmd pluginsdk.CommandRun, args noReplyArgs) (any, error) {
	if !a.userWord(cmd) {
		return nil, errNoReplyUser
	}
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	return nil, a.noReply(ctx, s, args.Back)
}

func (a *app) noReply(ctx context.Context, s *session, back bool) error {
	return a.changeNeed(ctx, s, func(r *record, turn int) error { return r.setNoReply(turn, back) })
}

func (r *record) setNoReply(turn int, back bool) error {
	way := noReplyWay(*r)
	switch {
	case back && way != noReplyBack:
		return errNoReplyBack
	case !back && way != noReplyClear:
		return errNoReplyNone
	case back:
		r.bringNeedBack()
	default:
		r.clearNeed(turn)
	}
	return nil
}

func (r *record) readEndWords() bool {
	unread := r.EndWords.Text != ""
	r.EndWords.Text = ""
	return unread
}

func (s *session) wordsRead() {
	if s.edit((*record).readEndWords) {
		s.changed(changeUpdate, true)
	}
}

func (a *app) onScreen(workspaceID, sid string) bool {
	return slices.Contains(a.sessionsInFront(workspaceID), sid) || a.chatRoutes.onMobile(workspaceID, sid)
}

func (u *uiState) sessionsInFront(workspaceID string) []string {
	u.uiMu.Lock()
	defer u.uiMu.Unlock()
	if !u.present[workspaceID] {
		return nil
	}
	return openSessions(u.screens[workspaceID])
}

func openSessions(ui contract.UIScreen) []string {
	var ids []string
	for _, local := range ui.ViewLocals(sectionID) {
		if id, ok := strings.CutPrefix(local, sessionLocal); ok && id != "" && id != ui.ScratchSession {
			ids = append(ids, id)
		}
	}
	return ids
}

func turnEndOf(rec record, turn int, entries, opens []*entry) asking.TurnEnd {
	e := asking.TurnEnd{Turn: turn, Verdict: rec.AskVerdict}
	e.Posted = slices.ContainsFunc(opens, func(en *entry) bool { return en.Turn == turn })
	for _, en := range slices.Backward(entries) {
		if en.Turn != turn {
			break
		}
		switch en.Kind {
		case entryAskDoc:
			e.Posted = true
		case entryAgent:
			if e.Text == "" {
				e.Text = en.Text
			}
		}
	}
	return e
}

func (r record) judgeable() bool {
	return r.Status == statusDone && r.ParentSession == "" && r.Card == nil && r.Run == nil && r.GateFor == nil && !r.isAside() && !r.quiet() && !r.restricted()
}

func (s *session) askAtEndLocked() {
	s.rec.dropQuestion()
	text := ""
	if !s.rec.quiet() && (s.rec.Card == nil || notesTurn(s.entries) != s.turn) {
		text = asking.EndAsk(turnEndOf(s.rec, s.turn, s.entries, s.opens))
	}
	if text != "" {
		at := s.lastEnd
		if at.IsZero() {
			at = time.Now().UTC()
		}
		s.rec.askInText(text, questionID(s.turn, s.entries), at)
	}
	s.rec.MayAsk = mayAsk(s.rec, s.turn, s.entries, s.opens)
}

func (s *session) toJudge(t agentsapi.Turn, seen bool) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.Status != statusDone || t.Stopped || s.deleted || s.running || s.turn != t.Turn || !s.rec.judgeable() {
		return "", false
	}
	e := turnEndOf(s.rec, s.turn, s.entries, s.opens)
	text, _ := s.masks.Text(asking.WithoutInsight(e.Text))
	if s.rec.EndWords.Turn != t.Turn {
		s.rec.EndWords = asking.EndWords{Turn: t.Turn}
		if !seen {
			s.rec.EndWords.Text = asking.LastWords(text)
		}
	}
	return text, !e.Posted && !e.Judged() && strings.TrimSpace(e.Text) != ""
}

func (s *session) takeVerdict(turn int, ask string, err error) (asks, still bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deleted || s.running || s.turn != turn || s.rec.Status != statusDone {
		return false, false
	}
	if err == nil && !turnEndOf(s.rec, s.turn, s.entries, s.opens).Judged() {
		s.rec.AskVerdict = &asking.Verdict{Turn: turn, Ask: ask, By: asking.ByModel}
		s.askAtEndLocked()
	}
	return s.asksLocked(), true
}

// notifyEnd posts the end of a turn after the model said if it waits for the user. Until then the mark of the end stays, so a
// stop of the plugin does not lose the notification.
func (a *app) notifyEnd(s *session, t agentsapi.Turn) {
	text, ok := s.toJudge(t, a.onScreen(t.Workspace, t.Session))
	by := s.snapshot().Agent
	if !ok || !rolesPart(a).summarizes(by) {
		a.postEnd(s, t)
		return
	}
	s.mu.Lock()
	s.rec.noticeWaits()
	s.mu.Unlock()
	go func() {
		ask, err := asking.Judge(a.host.Own("judge the end of a turn"), a.quit, func(ctx context.Context, system, input string) (string, error) {
			return rolesPart(a).summarize(ctx, by, system, input)
		}, text)
		if err != nil {
			logError("judge the end of a turn", err)
		}
		asks, still := s.takeVerdict(t.Turn, ask, err)
		if still && err == nil {
			fmt.Fprintf(os.Stderr, "agents: needs you: %s turn %d (%s): waits %t, question mark %t\n", t.Session, t.Turn, by, ask != "", asking.ClosingQuestion(text) != "")
			s.changed(changeStatus, true)
		}
		t.Asks = asks
		if !still || !a.postEnd(s, t) {
			s.noticeOut(0)
		}
	}()
}
