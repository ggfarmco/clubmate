package main

import (
	"context"
	"errors"
	"slices"

	"clubmate/pkg/pluginsdk"
)

const (
	cmdGateApply    = "factory.gate-apply"
	markGateApplies = "you made this gate apply: "
)

var (
	errUserOnlyGateApply  = errors.New("only the user can make a gate apply to a card")
	errNoConditionalGate  = errors.New("this step has no gate that applies only on a condition")
	errGateAppliesAlready = errors.New("this gate applies to this card already")
)

type gateApplyArgs struct {
	Card string `json:"card"`
	Step string `json:"step"`
}

func gateApplyCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args gateApplyArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyGateApply
	}
	ws := cmd.WorkspaceID
	c, ok := a.store.card(ws, args.Card)
	if !ok {
		return nil, errCardNotFound
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	s, ok := stepOf(b, args.Step)
	if !ok || !decidedGate(s) || len(s.Gate.When) == 0 {
		return nil, errNoConditionalGate
	}
	g := *s.Gate
	updated, err := a.store.mutateCard(ctx, ws, c.ID, func(c *Card) error {
		if gateApplies(g, *c) {
			return errGateAppliesAlready
		}
		c.Conditions = append(slices.Clone(c.Conditions), g.When[0])
		return nil
	})
	if err != nil {
		return nil, err
	}
	if _, err := a.record(ctx, ws, updated, []Entry{{Kind: entryMark, By: actorOf(ctx), Step: s.ID, Text: markGateApplies + g.When[0]}}); err != nil {
		return nil, err
	}
	return a.withColumn(ws, updated), nil
}

func (a *app) skippedGate(ws string, b Board, c Card) (Step, bool) {
	skipped := a.skippedByAnalyst(ws, c)
	for _, id := range slices.Backward(routeOrder(b)) {
		s, ok := stepOf(b, id)
		if !ok || !decidedGate(s) || len(s.Gate.When) == 0 {
			continue
		}
		if _, was := skipped[id]; was && !gateApplies(*s.Gate, c) {
			return s, true
		}
	}
	return Step{}, false
}
