package main

import (
	"context"
	"errors"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/selfrepo"
)

var errNightUndo = errors.New("a night session can't undo a change")

type selfChangesResult struct {
	Changes []selfChange `json:"changes"`
}

type selfUndoArgs struct {
	Change string `json:"change"`
}

func (a *app) selfChangesCommand(ctx context.Context, _ pluginsdk.CommandRun) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, selfTimeout)
	defer cancel()
	list, err := a.self.Changes(ctx, selfrepo.ChangesLimit)
	if err != nil {
		return nil, err
	}
	return selfChangesResult{Changes: list}, nil
}

func (a *app) selfUndoCommand(ctx context.Context, cmd pluginsdk.CommandRun, args selfUndoArgs) (any, error) {
	if s := a.session(cmd.Caller); cmd.Agent && s != nil && s.snapshot().Night != "" {
		return nil, errNightUndo
	}
	ctx, cancel := context.WithTimeout(ctx, selfTimeout)
	defer cancel()
	err := a.self.Undo(ctx, args.Change, undoMark(cmd))
	a.refreshSettings(ctx)
	return nil, err
}

func undoMark(cmd pluginsdk.CommandRun) string {
	if cmd.Agent {
		return selfrepo.UndoneFrom + cmd.Caller + ": "
	}
	return selfrepo.Rejected
}

func (a *app) undoOffers(ctx context.Context, items []openItem) error {
	ctx, cancel := context.WithTimeout(ctx, selfTimeout)
	defer cancel()
	var picked []string
	for _, it := range items {
		picked = append(picked, it.Changes...)
	}
	return a.self.UndoAll(ctx, picked, selfrepo.Rejected)
}
