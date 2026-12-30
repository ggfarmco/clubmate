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

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/secretsapi"
)

const (
	needsOn  = "on"
	needsOff = "off"
)

var (
	errNeedsAgent = errors.New("only an agent session sets its own Needs you")
	errNeedsState = errors.New("state is on or off")
	errNeedsAsk   = fmt.Errorf("on needs ask: one sentence of at most %d characters that says what the user must answer or do", summaryRunes)
	errNeedsNoAsk = errors.New("off takes no ask")
	errNeedsCard  = errors.New("a card's session waits for the user through its card: ask with your question tool")
)

type needsYouArgs struct {
	State string `json:"state"`
	Ask   string `json:"ask"`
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
	waits, err := s.declareNeed(args.State == needsOn, oneLine(args.Ask))
	if err != nil {
		return nil, err
	}
	a.notes.persist(ctx, s)
	s.changed(changeStatus, true)
	return needsYouResult{NeedsYou: waits}, nil
}

func (s *session) declareNeed(on bool, ask string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	switch {
	case s.rec.closed():
		return false, errClosed
	case s.rec.Card != nil:
		return false, errNeedsCard
	}
	ask, names := s.masks.Text(ask)
	s.leakLocked(secretsapi.SurfaceTranscript, names)
	s.rec.AskVerdict = &asking.Verdict{Turn: s.turn, Ask: ask, By: asking.ByAgent}
	if on {
		s.rec.raiseDocs()
	} else {
		s.rec.parkDocs()
	}
	if s.rec.Status == statusDone {
		s.askAtEndLocked()
	}
	then := s.rec
	then.Status, then.Asks = statusDone, on
	return needsYou(then), nil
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

func (s *session) toJudge(t agentsapi.Turn) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.Status != statusDone || t.Stopped || s.deleted || s.running || s.turn != t.Turn || !s.rec.judgeable() {
		return "", false
	}
	e := turnEndOf(s.rec, s.turn, s.entries, s.opens)
	text, _ := s.masks.Text(asking.WithoutInsight(e.Text))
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

func (a *app) notifyEnd(s *session, t agentsapi.Turn) {
	text, ok := s.toJudge(t)
	if !ok || !a.setupChecks.canAsk() {
		a.postEnd(s, t)
		return
	}
	go func() {
		ask, err := asking.Judge(a.quit, a.askClaude, text)
		if err != nil {
			logError("judge the end of a turn", err)
		}
		asks, still := s.takeVerdict(t.Turn, ask, err)
		if !still {
			return
		}
		if err == nil {
			fmt.Fprintf(os.Stderr, "agents: needs you: %s turn %d (%s): waits %t, question mark %t\n", t.Session, t.Turn, s.snapshot().Agent, ask != "", asking.ClosingQuestion(text) != "")
			s.changed(changeStatus, true)
		}
		t.Asks = asks
		a.postEnd(s, t)
	}()
}

func (sc *setupChecks) canAsk() bool {
	_, err := sc.claude.Find()
	return err == nil
}
