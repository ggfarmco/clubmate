package main

import "context"

func (a *app) cardDone(ctx context.Context, ws string, c Card, commit string, wontDo bool) {
	if !wontDo {
		a.keepFindings(ws, c)
	}
	if commit != "" && !wontDo {
		a.keepFiles(ws, c.ID)
	}
	a.emit(ctx, topicCardDone, CardDone{Workspace: ws, Card: c.ID, Board: c.Board, Commit: commit, WontDo: wontDo})
}
