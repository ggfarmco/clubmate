package main

import (
	"context"
	"fmt"
	"os"
)

func (a *app) cardDone(ctx context.Context, ws string, c Card, by Address, commit string, wontDo bool) {
	if c.Part != nil {
		text := markLanded + short(commit)
		switch {
		case wontDo && by == "":
			text = markPlanChanged
		case wontDo:
			text = markLeftOut
		}
		a.tellParent(ctx, ws, c, by, text)
		return
	}
	a.emit(ctx, topicCardDone, CardDone{Workspace: ws, Card: c.ID, Board: c.Board, Commit: commit, WontDo: wontDo})
	switch {
	case wontDo:
	case commit == "":
		a.teamRetroLater(ws, c)
	default:
		if err := a.startTeamRetro(ctx, ws, c); err != nil {
			fmt.Fprintf(os.Stderr, "factory: start the retro of card #%d: %v\n", c.Number, err)
		}
		a.removeLeftWorktrees(ws, c)
	}
}
