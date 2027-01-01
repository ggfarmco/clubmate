package main

import "context"

func (a *app) cardDone(ctx context.Context, ws string, c Card, by Address, commit string, wontDo bool) {
	if !wontDo {
		a.keepFindings(ws, c)
	}
	if commit != "" && !wontDo {
		a.keepFiles(ws, c.ID)
	}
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
	if wontDo {
		return
	}
	if commit != "" {
		a.removeLeftWorktrees(ws, c)
	}
}
