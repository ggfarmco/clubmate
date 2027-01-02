package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/factory/internal/dayretro"
	"clubmate/plugins/internal/factoryapi"
)

func mayHandoffCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args factoryapi.MayHandoffArgs) (any, error) {
	if cmd.Agent || cmd.Via != viaAgents {
		return nil, errAgentsOnly
	}
	ws := cmd.WorkspaceID
	if dayretro.IsDay(args.Card) {
		return factoryapi.MayHandoffReply{Text: noHandoffDay}, nil
	}
	if args.Done {
		a.dropHanding(ctx, ws, args.Card, args.Request)
		return factoryapi.MayHandoffReply{OK: true}, nil
	}
	run, _, err := a.exec.RunFor(ctx, ws, args.Session)
	if err != nil {
		return nil, fmt.Errorf("find the run of the session: %w", err)
	}
	c, ok := a.store.card(ws, args.Card)
	if !ok {
		return factoryapi.MayHandoffReply{Text: errCardNotFound.Error()}, nil
	}
	if _, seated := a.store.seatOfRun(ws, c.ID, run); seated {
		return factoryapi.MayHandoffReply{Text: fmt.Sprintf(noHandoffExpert, cardNo(c))}, nil
	}
	cl, _ := a.store.claim(ws, c.ID)
	if why := noHandoff(c, cl, run, args.Request); why != "" {
		return factoryapi.MayHandoffReply{Text: fmt.Sprintf(why, cardNo(c))}, nil
	}
	b, step, ag, err := a.claimed(ws, c, cl)
	if err != nil {
		return nil, err
	}
	if !args.Prompt {
		return factoryapi.MayHandoffReply{OK: true}, nil
	}
	work, err := a.stepWork(ctx, ws, c, b, step, ag, cl)
	if err != nil {
		return nil, err
	}
	why, err := a.markHanding(ctx, ws, run, args)
	switch {
	case err != nil:
		return nil, fmt.Errorf("save the handoff: %w", err)
	case why != "":
		return factoryapi.MayHandoffReply{Text: fmt.Sprintf(why, cardNo(c))}, nil
	}
	a.keepBoardTexts(ctx, ws, b, step, cl)
	return factoryapi.MayHandoffReply{OK: true, Prompt: work.prompt}, nil
}

// markHanding looks at the card again under its lock, so either this handoff or a move to the fallback model goes on, never both.
// An automatic handoff has no request and leaves no mark.
func (a *app) markHanding(ctx context.Context, ws, run string, args factoryapi.MayHandoffArgs) (string, error) {
	if args.Request == "" {
		return "", nil
	}
	defer a.store.lock(ws)()
	c, ok := a.store.card(ws, args.Card)
	if !ok {
		return noHandoffOther, nil
	}
	cl, _ := a.store.claim(ws, args.Card)
	if why := noHandoff(c, cl, run, args.Request); why != "" {
		return why, nil
	}
	cl.Handing = &handingMark{Request: args.Request, Runtime: args.Runtime, Model: args.Model, Effort: args.Effort, At: a.now()}
	return "", a.store.setClaimLocked(ctx, ws, cl)
}

func (a *app) dropHanding(ctx context.Context, ws, card, request string) {
	cl, _ := a.store.claim(ws, card)
	a.store.updateClaim(ctx, ws, card, cl.Run, func(cl *claim) {
		if cl.Handing != nil && cl.Handing.Request == request {
			cl.Handing = nil
		}
	})
}

// handingPass finishes on the cards what a stop or a lost call left of a handoff.
func (a *app) handingPass(ctx context.Context, ws string) error {
	var errs []error
	for _, cl := range a.store.claimList(ws) {
		a.followHandoff(ctx, ws, cl.Card)
		cl, _ = a.store.claim(ws, cl.Card)
		if cl.Handing == nil || a.now().Sub(cl.Handing.At) < handingOld {
			continue
		}
		going, err := a.exec.HandsOver(ctx, cl.Run)
		if err != nil {
			errs = append(errs, fmt.Errorf("read the handoff of card %s: %w", cl.Card, err))
			continue
		}
		if a.followHandoff(ctx, ws, cl.Card); !going {
			a.dropHanding(ctx, ws, cl.Card, cl.Handing.Request)
		}
	}
	return errors.Join(errs...)
}

// followHandoff writes the next session of a run and its agent into the claim, and ends the wait for the limit of the session
// before. The card is written first: a stop between the two writes leaves the claim behind, and the next pass does it again.
func (a *app) followHandoff(ctx context.Context, ws, card string) {
	cl, held := a.store.claim(ws, card)
	if !held {
		return
	}
	on, ok := a.exec.RunsOn(cl.Run)
	if !ok || !cl.behind(on) {
		return
	}
	if err := a.goOnIn(ctx, ws, cl, on); err != nil {
		fmt.Fprintf(os.Stderr, "factory: go on with card %s in session %s: %v\n", card, on.Session, err)
	}
}

func (a *app) goOnIn(ctx context.Context, ws string, was claim, on runsOn) error {
	defer a.store.lock(ws)()
	c, ok := a.store.card(ws, was.Card)
	cl, held := a.store.claim(ws, was.Card)
	if !ok || !held || cl.Run != was.Run || !cl.behind(on) {
		return nil
	}
	if (on.Handed || cl.Handing != nil) && c.State == stateWaitsForLimit {
		now := a.now()
		a.store.standEndLocked(ctx, ws, c.ID, now)
		c.State, c.LimitBack, c.Limit, c.Updated = stateWorking, nil, nil, now
		if err := a.store.putCardLocked(ctx, ws, &c, now, nil); err != nil {
			return fmt.Errorf("save the card: %w", err)
		}
	}
	return a.store.setClaimLocked(ctx, ws, cl.goesTo(on))
}
