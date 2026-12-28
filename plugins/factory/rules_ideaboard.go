package main

import "slices"

func formBoard(asked string, boards []Board) (Board, bool) {
	if i := boardIndex(boards, asked); i >= 0 {
		return boards[i], true
	}
	if len(boards) == 0 {
		return Board{}, false
	}
	return boards[max(0, slices.IndexFunc(boards, func(b Board) bool { return b.Live }))], true
}

func boardIndex(boards []Board, id string) int {
	return slices.IndexFunc(boards, func(b Board) bool { return b.ID == id })
}

func (a *app) offeredBoards(ws string) []Board {
	return slices.DeleteFunc(a.store.boards(ws), func(b Board) bool { return a.stoppedHere(ws, b.ID) })
}
