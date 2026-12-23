package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"clubmate/pkg/id"
)

const (
	moveAfter  = 15 * time.Minute
	markMoved  = "moved to %s: %s is limited"
	movedLine  = "An earlier run of this step was stopped by a usage limit. Read `git status` and the worktree diff before you change files."
	whyNoMoved = "the limited run was closed"
)

func (a *app) moveLimited(ctx context.Context, ws string, rts *runtimeReader) error {
	var errs []error
	for _, cl := range a.store.claimList(ws) {
		ctx, ok := a.cardAction(ctx, ws, cl.Card)
		if !ok || a.claimHalted(ws, cl) {
			continue
		}
		if !cl.Moving {
			r, ok := a.moveTarget(ws, cl, rts)
			if !ok {
				continue
			}
			marked, err := a.markMoving(ctx, ws, cl, r)
			if err != nil {
				errs = append(errs, err)
			}
			if !marked {
				continue
			}
			cl, _ = a.store.claim(ws, cl.Card)
		}
		if err := a.exec.Stop(ctx, cl.Run); err != nil {
			fmt.Fprintf(os.Stderr, "factory: stop the limited run %s of card %s: %v\n", cl.Run, cl.Card, err)
			continue
		}
		a.swapMoved(ctx, ws, cl.Card, cl.Run)
	}
	return errors.Join(errs...)
}

func (a *app) moveTarget(ws string, cl claim, rts *runtimeReader) (route, bool) {
	c, ok := a.store.card(ws, cl.Card)
	if !ok || !cl.Started || c.State != stateWaitsForLimit || c.Landing != nil || c.Step != cl.Step {
		return route{}, false
	}
	if c.LimitBack != nil && !c.LimitBack.After(a.now().Add(moveAfter)) {
		return route{}, false
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return route{}, false
	}
	step, ok := stepOf(b, c.Step)
	if !ok {
		return route{}, false
	}
	ag, ok := a.fillerOf(ws, b, step, cl.Agent)
	if !ok || cmp.Or(cl.Runtime, ag.Runtime, defaultRuntime) != cmp.Or(ag.Runtime, defaultRuntime) {
		return route{}, false
	}
	r := a.route(ag, rts.of(b.Repo))
	return r, r.Kind == routeFallback
}

func (a *app) markMoving(ctx context.Context, ws string, cl claim, r route) (bool, error) {
	_, err := a.store.mutateCard(ctx, ws, cl.Card, func(c *Card) error {
		cur, ok := a.store.claim(ws, c.ID)
		if !ok || cur.Run != cl.Run || cur.Moving || c.State != stateWaitsForLimit || c.Landing != nil {
			return errNoChange
		}
		cur.Moving, cur.MoveRuntime, cur.MoveModel, cur.MoveEffort = true, r.Runtime, r.Model, r.Effort
		return a.store.setClaimLocked(ctx, ws, cur)
	})
	if errors.Is(err, errNoChange) {
		return false, nil
	}
	return err == nil, err
}

func (a *app) swapMoved(ctx context.Context, ws, card, run string) {
	var next claim
	var until *time.Time
	c, _, err := a.store.mutateGate(ctx, ws, card, func(c *Card, put func(Request) Request) error {
		cur, ok := a.store.claim(ws, c.ID)
		if !ok || cur.Run != run || !cur.Moving {
			return errNoChange
		}
		a.closeQuestions(ws, c.ID, run, put, verdictDropped, whyNoMoved)
		next = claim{
			Card: cur.Card, Step: cur.Step, Agent: cur.Agent, Run: id.New("fs"), At: a.now(), Tries: cur.Tries,
			Runtime: cur.MoveRuntime, Model: cur.MoveModel, Effort: cur.MoveEffort, Moved: true,
		}
		until = c.LimitBack
		if c.State == stateWaitsForLimit {
			a.store.standEndLocked(ctx, ws, c.ID, a.now())
		}
		c.State, c.Ask, c.LimitBack = stateWorking, "", nil
		return a.store.setClaimLocked(ctx, ws, next)
	})
	if err != nil {
		if !errors.Is(err, errNoChange) {
			fmt.Fprintf(os.Stderr, "factory: move the step of card %s: %v\n", card, err)
		}
		return
	}
	text := fmt.Sprintf(markMoved, modelName(Address(addrModel+":"+next.Runtime+"/"+next.Model)), a.runtimeOfMoved(ws, next))
	if until != nil {
		text += " until " + until.In(time.Local).Format(clockLayout)
	}
	if _, err := a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: next.Agent, Step: next.Step, Text: text, Run: next.Run}}); err != nil {
		fmt.Fprintf(os.Stderr, "factory: mark card %s: %v\n", card, err)
	}
	a.launch(ws, next)
}

func (a *app) runtimeOfMoved(ws string, cl claim) string {
	runtime, _ := a.runtimeOf(ws, cl.Agent)
	return cmp.Or(runtime, defaultRuntime)
}
