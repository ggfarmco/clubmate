package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"

	"clubmate/pkg/pluginsdk"
)

const (
	prActBack  = "back"
	prActRetry = "retry"

	markPRRetry = "you asked to open the pull request again"
	markGateNew = "waits for a new approval: this board lands its cards now"
)

var (
	errUserOnlyPR = errors.New("only the user can act on a card's pull request")
	errPRActWords = fmt.Errorf("invalid_params: do must be %s or %s", prActBack, prActRetry)
	errNoPRToSend = errors.New("this card has no pull request to send back now")
	errNoPRToOpen = errors.New("this card is not stuck on its pull request")
)

type prActArgs struct {
	Card string `json:"card"`
	Do   string `json:"do"`
	All  bool   `json:"all"`
}

type prActReply struct {
	Card  Card `json:"card"`
	Tried int  `json:"tried,omitempty"`
}

func prActCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args prActArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyPR
	}
	if args.Do != prActBack && args.Do != prActRetry {
		return nil, errPRActWords
	}
	ws := cmd.WorkspaceID
	c, ok := a.store.card(ws, args.Card)
	if !ok {
		return nil, errCardNotFound
	}
	if args.Do == prActBack {
		c, err := a.sendPRBack(ctx, ws, c.ID)
		return prActReply{Card: a.withColumn(ws, c)}, err
	}
	if !stuckOnPR(c) {
		return nil, errNoPRToOpen
	}
	cards := []Card{c}
	if args.All {
		cards = append(cards, a.sameCause(ws, c)...)
	}
	if c.Landing.Fail != nil {
		a.prs.resume(c.Landing.Fail.Host)
	}
	tried := 0
	for _, each := range cards {
		if err := a.retryPR(ctx, ws, each.ID); err != nil {
			if each.ID == c.ID {
				return nil, err
			}
			fmt.Fprintf(os.Stderr, "factory: try card #%d again: %v\n", each.Number, err)
			continue
		}
		tried++
	}
	c, _ = a.store.card(ws, c.ID)
	return prActReply{Card: a.withColumn(ws, c), Tried: tried}, nil
}

func (a *app) sendPRBack(ctx context.Context, ws, card string) (Card, error) {
	var entries []Entry
	c, err := a.store.mutateCard(ctx, ws, card, func(c *Card) error {
		b, ok := a.store.board(ws, c.Board)
		if !ok {
			return errBoardNotFound
		}
		if c.State != statePullRequest && c.State != statePRClosed && !stuckOnPR(*c) {
			return errNoPRToSend
		}
		to, ok := lastCodeStep(b)
		if !ok {
			return errNoCodeStep
		}
		if err := mayEnter(ctx, b, to.ID); err != nil {
			return err
		}
		text := backText(*c)
		from := c.Step
		enter(c, b, to.ID)
		c.Why, c.Now = "", nil
		entries = []Entry{
			{Kind: entryMove, By: actorOf(ctx), From: from, To: to.ID, Back: true},
			{Kind: entryPost, By: actorOf(ctx), Step: to.ID, Text: text},
		}
		return nil
	})
	if err != nil {
		return Card{}, err
	}
	_, err = a.record(ctx, ws, c, entries)
	return c, err
}

func (a *app) retryPR(ctx context.Context, ws, card string) error {
	c, err := a.store.mutateCard(ctx, ws, card, func(c *Card) error {
		if !stuckOnPR(*c) {
			return errNoPRToOpen
		}
		if err := mayWake(ctx, "Trying again"); err != nil {
			return err
		}
		l := c.Landing
		fail := l.Fail
		l.Asked, l.Refused, l.Waits, l.Fail, l.Over = false, 0, "", nil, false
		switch {
		case fail == nil:
		case fail.Kind == failUnseen:
			l.Repo, l.Account = fail.Detail, fail.Account
		case fail.Kind == failBase && prIsOpen(c.PR):
			l.Base, c.PR.Base = fail.Account, fail.Account
		}
		c.State, c.Why = stateQueued, ""
		return nil
	})
	if err != nil {
		return err
	}
	a.markFailed(prKey+card, false)
	_, err = a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: actorOf(ctx), Step: c.Step, Text: markPRRetry}})
	return err
}

func (a *app) sameCause(ws string, c Card) []Card {
	if c.Landing.Fail == nil {
		return nil
	}
	return slices.DeleteFunc(a.store.cards(ws, ""), func(o Card) bool {
		return o.ID == c.ID || !stuckOnPR(o) || o.Landing.Fail == nil || !o.Landing.Fail.same(*c.Landing.Fail)
	})
}

func (a *app) askNewYes(ctx context.Context, ws string) {
	for _, c := range a.store.cards(ws, "") {
		b, ok := a.store.board(ws, c.Board)
		if !ok || !stuckOnPR(c) || endsOf(b, c) == endsPR {
			continue
		}
		var opened *Request
		cur, _, err := a.store.mutateGate(ctx, ws, c.ID, func(c *Card, put func(Request) Request) error {
			b, ok := a.store.board(ws, c.Board)
			if !ok || !stuckOnPR(*c) || endsOf(b, *c) == endsPR {
				return errNoChange
			}
			c.Landing, c.Why = nil, ""
			r := openGate(*c, Gate{Decider: humanDecider(b, *c, c.Step)}, userLocal, a.now())
			r.Ends = new(endsOf(b, *c))
			r = put(r)
			c.State, opened = stateWaitsForApproval, &r
			return nil
		})
		if err == nil {
			err = a.tellReturned(ctx, ws, cur, *opened, markGateNew)
		}
		if ignoreNoChange(err) != nil {
			fmt.Fprintf(os.Stderr, "factory: ask again for card #%d: %v\n", c.Number, err)
		}
	}
}

func stuckOnPR(c Card) bool {
	return c.State == stateBlocked && c.Landing.asksPR()
}
