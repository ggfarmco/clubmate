package main

import (
	"slices"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

func formBoard(asked string, boards []Board) (Board, bool) {
	if i := boardIndex(boards, asked); i >= 0 {
		return boards[i], true
	}
	if len(boards) == 0 {
		return Board{}, false
	}
	return boards[max(0, slices.IndexFunc(boards, func(b Board) bool { return b.Live }))], true
}

// ideaPlace names the board that the form opens on. A person may have rights on named boards only, so without a board the core shuts the form for them.
// The owner's form picks its own first board.
func (a *app) ideaPlace(offered []Board) place {
	b, ok := formBoard("", offered)
	if a.me == nil || !ok {
		return place{Route: screenIdea}
	}
	return place{screenIdea, sdui.Params{paramBoard: b.ID}}
}

func boardIndex(boards []Board, id string) int {
	return slices.IndexFunc(boards, func(b Board) bool { return b.ID == id })
}

func (a *app) offeredBoards(ws string) []Board {
	return slices.DeleteFunc(a.store.boards(ws), func(b Board) bool {
		return a.me != nil && !a.me.by.MayOn(b.ID, contract.RightBoardAct)
	})
}
