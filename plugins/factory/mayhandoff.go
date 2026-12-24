package main

import (
	"context"
	"errors"
	"fmt"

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
	run, _, err := a.exec.RunFor(ctx, ws, args.Session)
	if err != nil {
		return nil, fmt.Errorf("find the run of the session: %w", err)
	}
	c, ok := a.store.card(ws, args.Card)
	if !ok {
		return factoryapi.MayHandoffReply{Text: errCardNotFound.Error()}, nil
	}
	if _, seated := a.seatOfRun(ws, c.ID, run); seated {
		return factoryapi.MayHandoffReply{Text: fmt.Sprintf(noHandoffExpert, cardNo(c))}, nil
	}
	cl, _ := a.store.claim(ws, c.ID)
	if why := noHandoff(c, cl, run); why != "" {
		return factoryapi.MayHandoffReply{Text: fmt.Sprintf(why, cardNo(c))}, nil
	}
	b, step, ag, err := a.claimed(ws, c, cl)
	if err != nil {
		return nil, err
	}
	if err := a.still(ctx, ws, b.ID); err != nil {
		if gone, ok := errors.AsType[engineElsewhere](err); ok {
			return factoryapi.MayHandoffReply{Text: gone.toAgent().Error()}, nil
		}
		return nil, err
	}
	if !args.Prompt {
		return factoryapi.MayHandoffReply{OK: true}, nil
	}
	work, err := a.stepWork(ctx, ws, c, b, step, ag, cl)
	if err != nil {
		return nil, err
	}
	a.keepBoardTexts(ctx, ws, b, step, cl)
	return factoryapi.MayHandoffReply{OK: true, Prompt: work.prompt}, nil
}
