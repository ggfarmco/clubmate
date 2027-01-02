package main

import (
	"context"
	"fmt"
	"slices"
)

var haltedKinds = []string{execAsks, execLimit, execLimitOver, execFailed, execLandWaits, execLandRefused}

func (a *app) halted(ws, card, run string) bool {
	cl, held := a.store.claim(ws, card)
	return held && cl.Run == run && a.store.staleClaim(ws, cl)
}

func (a *app) stopRun(ctx context.Context, ws, card, run string) error {
	ctx, cancel := context.WithTimeout(ctx, stopTimeout)
	defer cancel()
	if err := a.exec.Stop(ctx, run); err != nil {
		return fmt.Errorf("stop run %s: %w", run, err)
	}
	return a.store.endPast(ctx, ws, card, run)
}

func (a *app) dropsEvent(ev ExecEvent) bool {
	return slices.Contains(haltedKinds, ev.Kind) && a.halted(ev.Workspace, ev.Card, ev.Run)
}
