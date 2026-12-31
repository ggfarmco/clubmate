package main

import "slices"

type partMoveFacts struct {
	Claimed bool
	Asked   bool
	CanLand bool
}

// partMoves gives the steps where the user may move a part. A part follows its card, so there are none unless the step of the part waits for the user themself.
// Done is not one of them: only the landing in the branch of the card makes a part done. Without an agent that can land it, the landing is not one either.
func partMoves(b Board, part, parent Card, f partMoveFacts) []string {
	if parent.State != stateParts || partClosed(part) || part.State != stateAsksYou || f.Claimed || f.Asked {
		return nil
	}
	var out []string
	for _, id := range routeOrder(b) {
		s, _ := stepOf(b, id)
		if id == part.Step || columnKind(b, s.Column) == columnDone || isFinal(s) && !f.CanLand {
			continue
		}
		out = append(out, id)
	}
	return out
}

// partMovesOf reads only the store, so it may run under the lock of the card.
func (a *app) partMovesOf(ws string, part Card) []string {
	parent, ok := a.parentOf(ws, part)
	if !ok {
		return nil
	}
	b, ok := a.store.board(ws, part.Board)
	if !ok {
		return nil
	}
	_, claimed := a.store.claim(ws, part.ID)
	_, asked := openQuestion(a.store.requestsOf(ws, part.ID), "")
	_, lands := a.codeRun(ws, part, b)
	if code, ok := lastCodeStep(b); ok && !lands {
		lands = agentLeads(b, code)
	}
	return partMoves(b, part, parent, partMoveFacts{Claimed: claimed, Asked: asked, CanLand: lands})
}

// movesOf gives the steps of the form Move.
func (a *app) movesOf(ws string, b Board, c Card) []string {
	if c.Part != nil {
		return a.partMovesOf(ws, c)
	}
	return slices.DeleteFunc(routeOrder(b), func(id string) bool { return id == c.Step })
}

// mayMovePart refuses a move of a part to a step that partMoves does not give.
func (a *app) mayMovePart(ws string, c Card, to string) error {
	if parent, part := a.parentOf(ws, c); part && !slices.Contains(a.partMovesOf(ws, c), to) {
		return partFollows(parent)
	}
	return nil
}
