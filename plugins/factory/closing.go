package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/backlogapi"
)

const (
	requestClose = "close"

	verdictClose = "close"
	verdictKeep  = "keep"

	markSuggestedClosing = "suggested closing"
	markKept             = "kept it and restarted"

	whyVerdictMoved = "a gate's verdict moved the card"

	maxCloseReason = 500
	maxCloseNote   = 2000
)

var (
	errUserOnlyClosing = errors.New("only the user closes or keeps a card that an agent suggests closing")
	errCloseAnswer     = errors.New("invalid_params: answer must be close or keep")
	errCloseNote       = fmt.Errorf("invalid_params: note is longer than %d characters", maxCloseNote)
	errNextOrClose     = errors.New("invalid_params: give next or close, not both")
	errCloseReason     = fmt.Errorf("invalid_params: close is longer than %d characters", maxCloseReason)
	errStepGone        = errors.New("the board no longer has the step of this card: move the card")
	errCloseRequest    = errors.New("only the user answers a suggestion to close a card")
)

type Kept struct {
	Request string    `json:"request"`
	Note    string    `json:"note,omitempty"`
	At      time.Time `json:"at"`
}

type closeAnswerArgs struct {
	Card    string `json:"card"`
	Request string `json:"request"`
	Answer  string `json:"answer"`
	Note    string `json:"note"`
}

func openClose(reqs []Request) (Request, bool) {
	for _, r := range slices.Backward(reqs) {
		if r.Kind == requestClose && r.Verdict == nil {
			return r, true
		}
	}
	return Request{}, false
}

func (s *store) closingOf(ws, card string) (Request, bool) {
	return openClose(s.requestsOf(ws, card))
}

func closeAsked(c Card, reqs []Request) (Request, bool) {
	r, ok := openClose(reqs)
	return r, ok && c.State == stateAsksYou
}

func (s *store) closeAsk(ws string, c Card) (Request, bool) {
	return closeAsked(c, s.requestsOf(ws, c.ID))
}

func (a *app) suggestClosing(ctx context.Context, ws, cardID, reason string, leave func(*Card) ([]Entry, error)) (Card, []Entry, error) {
	var entries []Entry
	c, _, err := a.store.mutateGate(ctx, ws, cardID, func(c *Card, put func(Request) Request) error {
		cl, _ := a.store.claim(ws, c.ID)
		left, err := leave(c)
		if err != nil {
			return err
		}
		put(Request{Step: c.Step, Kind: requestClose, From: cl.Agent, To: userLocal, Decider: userLocal, Created: a.now(), Ask: reason})
		c.State, c.Ask, c.Why, c.LimitBack = stateAsksYou, reason, "", nil
		c.noWait()
		entries = append(left, Entry{Kind: entryMark, By: cl.Agent, Step: c.Step, Text: markSuggestedClosing, Why: reason, Run: cl.Run})
		return nil
	})
	if err != nil {
		return Card{}, nil, err
	}
	stored, err := a.record(ctx, ws, c, entries)
	return c, stored, err
}

func closeAnswerCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args closeAnswerArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyClosing
	}
	note := strings.TrimSpace(args.Note)
	if len([]rune(note)) > maxCloseNote {
		return nil, errCloseNote
	}
	ws := cmd.WorkspaceID
	c, ok := a.store.card(ws, args.Card)
	if !ok {
		return nil, errCardNotFound
	}
	var err error
	switch args.Answer {
	case verdictClose:
		end := Ended{Why: backlogapi.WhyWontDo, Reason: note, By: actorOf(ctx), At: a.now()}
		err = a.endCardBy(ctx, ws, c.ID, args.Request, end, markWontDo, nil)
	case verdictKeep:
		err = a.keepCard(ctx, ws, c.ID, args.Request, note)
	default:
		return nil, errCloseAnswer
	}
	if err != nil {
		return nil, err
	}
	c, _ = a.store.card(ws, c.ID)
	return a.withColumn(ws, c), nil
}

func (a *app) keepCard(ctx context.Context, ws, cardID, request, note string) error {
	now := a.now()
	c, _, err := a.store.mutateGate(ctx, ws, cardID, func(c *Card, put func(Request) Request) error {
		r, ok := a.store.closingOf(ws, c.ID)
		if !ok || r.ID != request {
			return errNoChange
		}
		if !a.store.stepStands(ws, *c) {
			return errStepGone
		}
		r.Verdict = &Verdict{Kind: verdictKeep, Notes: note, By: actorOf(ctx), At: now}
		put(r)
		c.State, c.Ask, c.Why, c.LimitBack = stateQueued, "", "", nil
		c.noWait()
		c.Kept = &Kept{Request: r.ID, Note: note, At: now}
		return nil
	})
	if errors.Is(err, errNoChange) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: actorOf(ctx), Step: c.Step, Text: markKept, Why: note}})
	a.poke(ws)
	return err
}

func (s *store) stepStands(ws string, c Card) bool {
	b, ok := s.board(ws, c.Board)
	if !ok {
		return false
	}
	_, ok = stepOf(b, c.Step)
	return ok
}

func (a *app) dropAsks(ctx context.Context, ws, cardID string, b Board) {
	_, _, err := a.store.mutateGate(ctx, ws, cardID, func(c *Card, put func(Request) Request) error {
		dropped := a.putClosingDropped(ws, c.ID, put, askBoardChanged)
		if r, ok := a.store.waitingGate(ws, *c); ok && !hasStep(b, c.Step) {
			r.Verdict = &Verdict{Kind: verdictDropped, Notes: askBoardChanged, By: userLocal, At: a.now()}
			put(r)
			dropped = true
		}
		if !dropped {
			return errNoChange
		}
		return nil
	})
	if err != nil && !errors.Is(err, errNoChange) {
		fmt.Fprintf(os.Stderr, "factory: drop the requests of card %s after a board change: %v\n", cardID, err)
	}
}

func (a *app) putClosingDropped(ws, card string, put func(Request) Request, why string) bool {
	r, ok := a.store.closingOf(ws, card)
	if !ok {
		return false
	}
	r.Verdict = &Verdict{Kind: verdictDropped, Notes: why, By: userLocal, At: a.now()}
	put(r)
	return true
}

func keptPrompt(c Card) string {
	var p strings.Builder
	p.WriteString("## The user kept this card\n")
	p.WriteString("This step suggested closing the card. The user kept it and started the step again.\n")
	if c.Kept.Note != "" {
		p.WriteString("The user's note: " + c.Kept.Note + "\n")
	}
	p.WriteString("Do the step. Do not suggest closing the card again for the same reason.")
	return p.String()
}
