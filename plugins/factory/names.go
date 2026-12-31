package main

import (
	"context"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

func namesCommand(a *app, _ context.Context, cmd pluginsdk.CommandRun) (any, error) {
	ws := cmd.WorkspaceID
	boards := map[string]Board{}
	for _, b := range a.store.boards(ws) {
		boards[b.ID] = b
	}
	cards := a.store.cards(ws, "")
	out := contract.Names{Items: make([]contract.Name, 0, len(cards))}
	for _, c := range cards {
		n := contract.Name{
			Activity: pageActivity(cardPage(c.ID)),
			Number:   c.Number,
			Title:    c.Title,
			State:    a.nameState(ws, boards[c.Board], c),
			At:       c.Updated.Unix(),
			Ended:    closed(c.State),
			Parked:   c.State == stateWontDo,
		}
		if open := a.pageActivity(ws, a.cardTarget(ws, c.ID)); open != n.Activity {
			n.Open = open
		}
		out.Items = append(out.Items, n)
	}
	return out, nil
}

func (a *app) nameState(ws string, b Board, c Card) string {
	if closed(c.State) {
		text, _ := a.stateLine(ws, b, c)
		return text
	}
	s, _ := stepOf(b, c.Step)
	return roleTitle(b, s)
}
