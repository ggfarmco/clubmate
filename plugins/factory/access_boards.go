package main

import (
	"context"
	"errors"
	"slices"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

var errCoreOnly = errors.New("only the core asks for the boards of an object")

// accessBoardsCommand tells the core on which boards the named objects are, so the core can weigh the right of a person.
// An unknown object or kind has no board, and the core then refuses in the same words as for a hidden one.
func accessBoardsCommand(a *app, _ context.Context, cmd pluginsdk.CommandRun, args contract.AccessBoards) (any, error) {
	if cmd.Agent || cmd.Caller != "" || cmd.Via != pluginsdk.ViaCore {
		return nil, errCoreOnly
	}
	out := contract.AccessBoardsResult{Boards: []string{}}
	for _, id := range args.IDs {
		board, ok := a.boardOfObject(cmd.WorkspaceID, args.Kind, id)
		if !ok {
			return contract.AccessBoardsResult{Boards: []string{}}, nil
		}
		if !slices.Contains(out.Boards, board) {
			out.Boards = append(out.Boards, board)
		}
	}
	return out, nil
}

// boardsOutsideCommand gives the ids of the boards that the person of the call does not see. The page People needs them to leave the
// access of others to these boards as it is, and shows only their count.
func boardsOutsideCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if by, ok := pluginsdk.SubjectFrom(ctx); ok && !givesAccess(by) {
		return nil, pluginsdk.ErrBoardRight
	}
	out := []string{}
	if a.me == nil {
		return out, nil
	}
	seen := a.store.boards(cmd.WorkspaceID)
	for _, b := range a.me.base.store.boards(cmd.WorkspaceID) {
		if !slices.ContainsFunc(seen, func(s Board) bool { return s.ID == b.ID }) {
			out = append(out, b.ID)
		}
	}
	return out, nil
}

func (a *app) boardOfObject(ws, kind, id string) (string, bool) {
	switch kind {
	case contract.OnBoard:
		_, ok := a.store.storedBoard(ws, id)
		return id, ok
	case contract.OnRequest:
		r, ok := a.store.request(ws, id)
		if !ok {
			return "", false
		}
		id = r.Card
	case contract.OnDoc:
		card, _, _, ok := agentsapi.CutAskDocPage(id)
		if !ok {
			return "", false
		}
		id = card
	case contract.OnCard:
	default:
		return "", false
	}
	c, ok := a.store.card(ws, id)
	if !ok && kind == contract.OnCard {
		c, ok = a.cardByNumber(ws, id)
	}
	board := liveBoard(c.Board)
	if _, live := a.store.storedBoard(ws, board); !live {
		return "", false
	}
	return board, ok
}

func (a *app) cardByNumber(ws, ref string) (Card, bool) {
	c, err := a.store.findCard(ws, ref)
	return c, err == nil
}
