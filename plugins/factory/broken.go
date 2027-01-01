package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/backlogapi"
)

const (
	actMoreRounds = "moreRounds"
	actByHand     = "byHand"
	actToAnalyst  = "toAnalyst"
	actWontDo     = "wontDo"

	labelByHand    = "Take it by hand"
	labelToAnalyst = "To the Analyst"

	maxMoreRounds = 10

	markMoreRounds = "more rounds: "
	markByHand     = "taken by hand"
	askByHand      = "You took this card by hand: move it when you are done."
	roleAnalyst    = "analyst"

	capBefore = "old"
)

var (
	errUserOnlyBroken = errors.New("only the user can act on a broken card")
	errNotBroken      = errors.New("only a stuck card has these actions (blocked, or past its round cap)")
	errNoAnalystStep  = errors.New("the board has no analyst step")
	errCapDecided     = errors.New("this stop is already decided")
	errActUnknown     = fmt.Errorf("invalid_params: act must be %s, %s, %s or %s", actMoreRounds, actByHand, actToAnalyst, actWontDo)
	errRoundsRange    = fmt.Errorf("invalid_params: rounds must be from 1 to %d", maxMoreRounds)
)

type brokenArgs struct {
	Card    string `json:"card"`
	Act     string `json:"act"`
	Rounds  int    `json:"rounds"`
	Request string `json:"request,omitempty"`
}

func brokenCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args brokenArgs) (any, error) {
	if !isRelayedUser(cmd, args.Request) {
		return nil, errUserOnlyBroken
	}
	if !slices.Contains([]string{actMoreRounds, actByHand, actToAnalyst, actWontDo}, args.Act) {
		return nil, errActUnknown
	}
	if args.Rounds < 0 || args.Rounds > maxMoreRounds {
		return nil, errRoundsRange
	}
	ws := cmd.WorkspaceID
	c, ok := a.store.card(ws, args.Card)
	if !ok {
		return nil, errCardNotFound
	}
	check := brokenCheck(args.Request)
	if err := check.run(c); err != nil {
		return nil, err
	}
	if parent, part := a.parentOf(ws, c); part && (args.Act == actByHand || args.Act == actToAnalyst) {
		return nil, partFollows(parent)
	}
	switch args.Act {
	case actMoreRounds:
		if stuckOnPR(c) {
			if err := a.retryPR(ctx, ws, c.ID); err != nil {
				return nil, err
			}
			c, _ = a.store.card(ws, c.ID)
			return a.withColumn(ws, c), nil
		}
		return a.moreRounds(ctx, ws, c.ID, cmp.Or(args.Rounds, 1), check)
	case actByHand:
		return a.byHand(ctx, ws, c, args.Request == "", check)
	case actToAnalyst:
		return a.toAnalyst(ctx, ws, c, check)
	}
	if args.Request != "" {
		if err := a.endCard(ctx, ws, c.ID, Ended{Why: backlogapi.WhyWontDo, By: actorOf(ctx), At: a.now()}, markWontDo, check); err != nil {
			return nil, err
		}
		c, _ = a.store.card(ws, c.ID)
		return a.withColumn(ws, c), nil
	}
	wontDo := true
	return cardSetCommand(a, ctx, cmd, cardSetArgs{Card: c.ID, WontDo: &wontDo})
}

type cardCheck func(Card) error

func (f cardCheck) run(c Card) error {
	if f == nil {
		return nil
	}
	return f(c)
}

func brokenCheck(request string) cardCheck {
	return func(c Card) error {
		switch {
		case request != "" && (c.State != stateCapReached || c.CapID != request):
			return errCapDecided
		case c.State != stateBlocked && c.State != stateCapReached:
			return errNotBroken
		}
		return nil
	}
}

func (a *app) moreRounds(ctx context.Context, ws, card string, rounds int, check cardCheck) (any, error) {
	c, _, err := a.store.mutateGate(ctx, ws, card, func(c *Card, put func(Request) Request) error {
		if err := check.run(*c); err != nil {
			return err
		}
		b, ok := a.store.board(ws, c.Board)
		if !ok {
			return errBoardNotFound
		}
		if err := mayEnter(ctx, b, c.Step); err != nil {
			return err
		}
		for _, m := range b.Moves {
			key := m.From + ">" + m.To
			if m.From == c.Step && m.Back && c.Loops[key] >= m.Cap {
				c.Loops[key] = max(0, c.Loops[key]-rounds)
			}
		}
		if c.Landing != nil {
			c.Landing.Refused, c.Landing.Asked, c.Landing.Waits, c.Landing.Fail = 0, false, "", nil
		}
		c.State, c.Why, c.Ask = stateQueued, "", ""
		return nil
	})
	if err != nil {
		return nil, err
	}
	if _, err := a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: actorOf(ctx), Step: c.Step, Text: fmt.Sprintf("%s+%d", markMoreRounds, rounds)}}); err != nil {
		return nil, err
	}
	return a.withColumn(ws, c), nil
}

func (a *app) byHand(ctx context.Context, ws string, c Card, open bool, check cardCheck) (any, error) {
	if run, ok := a.lastRun(ws, c); ok && open && actorOf(ctx) == userLocal {
		if _, err := a.exec.OpenSession(ctx, run, false); err != nil {
			fmt.Fprintf(os.Stderr, "factory: open the run of card #%d: %v\n", c.Number, err)
		}
	}
	updated, _, err := a.store.mutateGate(ctx, ws, c.ID, func(c *Card, put func(Request) Request) error {
		if err := check.run(*c); err != nil {
			return err
		}
		if _, held := a.store.claim(ws, c.ID); held {
			if err := a.store.dropClaimLocked(ctx, ws, c.ID); err != nil {
				return err
			}
		}
		c.State, c.Ask, c.HandBy, c.Why = stateAsksYou, askByHand, actorOf(ctx), ""
		return nil
	})
	if err != nil {
		return nil, err
	}
	if _, err := a.record(ctx, ws, updated, []Entry{{Kind: entryMark, By: actorOf(ctx), Step: updated.Step, Text: markByHand}}); err != nil {
		return nil, err
	}
	return a.withColumn(ws, updated), nil
}

func (a *app) toAnalyst(ctx context.Context, ws string, c Card, check cardCheck) (any, error) {
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	step, ok := backToAnalyst(b)
	if !ok {
		return nil, errNoAnalystStep
	}
	return a.moveByHand(ctx, ws, moveArgs{Card: c.ID, Step: step, Why: "sent back to the Analyst by hand"}, "", check)
}

func (a *app) lastRun(ws string, c Card) (string, bool) {
	if cl, ok := a.store.claim(ws, c.ID); ok {
		return cl.Run, true
	}
	runs := a.store.stepRuns(ws, c.ID)
	if len(runs) == 0 {
		return "", false
	}
	return runs[len(runs)-1].Run, true
}
