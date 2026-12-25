package main

import (
	"cmp"
	"slices"
)

func formBoard(open, last string, boards []Board) (Board, bool) {
	for _, id := range []string{open, last} {
		if i := boardIndex(boards, id); i >= 0 {
			return boards[i], true
		}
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

func (a *app) ideaPick(ws string, f pageForm) (Board, pageForm, bool) {
	boards := a.offeredBoards(ws)
	b, ok := formBoard(cmp.Or(f.Board, f.Open), a.store.lastBoard(ws), boards)
	if !ok {
		return Board{}, pageForm{Kind: pageIdea}, false
	}
	if f.Board != b.ID {
		was, _ := a.store.board(ws, f.Board)
		f.Branch = f.Branch.carried(was, b)
	}
	f.Kind, f.Board = pageIdea, b.ID
	return b, f, true
}

func (p branchPick) carried(from, to Board) branchPick {
	if p.Typing || p.Err != "" || from.Repo != to.Repo || p.Value == baseOf(to) {
		return branchPick{}
	}
	return p
}
