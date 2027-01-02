package main

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"
)

const (
	partMark     = "~"
	partLandStep = "part-landing"
	partLandWord = "Landing in the branch of #"
)

// errPartHistory refuses every act on a part: cards with parts are closed, and their parts are only read.
var errPartHistory = errors.New("parts are history: nothing changes them now. Work on the card itself, or add a card")

func (s *store) parentOf(ws string, part Card) (Card, bool) {
	if part.Part == nil {
		return Card{}, false
	}
	return s.card(ws, part.Part.Parent)
}

func partBoardID(live, parent string) string {
	return live + partMark + parent
}

func liveBoard(id string) string {
	live, _, _ := strings.Cut(id, partMark)
	return live
}

func onBoard(b Board, c Card) bool { return liveBoard(c.Board) == liveBoard(b.ID) }

func derivedBoard(id string) bool {
	return strings.Contains(id, partMark)
}

func partBoard(b Board, parent Card) Board {
	b = b.clone()
	out := b
	out.ID, out.Base, out.Pending, out.Risk, out.Ends = partBoardID(b.ID, parent.ID), parent.Branch, nil, nil, ""
	out.EndsProposed, out.PendingBy, out.OnAsk = nil, nil, ""
	out.Steps, out.Moves = nil, nil
	if code, ok := developerStep(b); ok {
		code.SameAgentAs = ""
		out.Steps = append(out.Steps, code)
		if next, ok := mainNext(b, code.ID); ok {
			if review, ok := stepOf(b, next); ok && review.Gate == nil && columnKind(b, review.Column) != columnDone {
				out.Steps = append(out.Steps, review)
			}
		}
	}
	land := Step{ID: partLandStep, Column: columnOf(b, columnMerge)}
	if i := slices.IndexFunc(b.Steps, func(s Step) bool { return s.Gate != nil && s.Gate.Final }); i >= 0 {
		land.ID, land.Column = b.Steps[i].ID, b.Steps[i].Column
	}
	land.Title, land.Gate = partLandWord+cardNo(parent), &Gate{Final: true}
	done := Step{ID: stateDone, Title: "Done", Column: columnOf(b, columnDone)}
	if id, ok := doneStep(b); ok {
		done, _ = stepOf(b, id)
	}
	out.Steps = append(out.Steps, land, done)
	for i := range out.Steps {
		out.Steps[i].Experts = nil
		if out.Steps[i].Gate != nil {
			out.Steps[i].Gate.Committee = nil
		}
	}
	for _, m := range b.Moves {
		if hasStep(out, m.From) && hasStep(out, m.To) {
			out.Moves = append(out.Moves, m)
		}
	}
	for i, s := range out.Steps[1:] {
		if _, ok := mainNext(out, out.Steps[i].ID); !ok {
			out.Moves = append(out.Moves, Move{From: out.Steps[i].ID, To: s.ID})
		}
	}
	return out
}

// partsSection tells the developer of a card that was once built in parts what its branch has and what is left.
func partsSection(parts []Card) string {
	var done, left []string
	for _, p := range slices.SortedFunc(slices.Values(parts), func(x, y Card) int { return cmp.Compare(x.Part.N, y.Part.N) }) {
		if p.State == stateDone {
			done = append(done, "- "+partLine(p))
			continue
		}
		left = append(left, "- "+partLine(p))
	}
	if len(done)+len(left) == 0 {
		return ""
	}
	out := []string{"## Its parts", "This card was built in parts. Clubmate does not do that any more: you build what is left, alone, in the branch of the card. Do not build a done part again, and build a part that the user left out only when the card asks for it."}
	if len(done) > 0 {
		out = append(append(out, "Done, in the branch of this card:"), done...)
	}
	if len(left) > 0 {
		out = append(append(out, "Left. Work in another branch is not in yours: look at it, and take what is good:"), left...)
	}
	return strings.Join(out, "\n") + "\n"
}

func cardNo(c Card) string {
	if c.Part == nil {
		return strconv.Itoa(c.Number)
	}
	return strconv.Itoa(c.Number) + "." + strconv.Itoa(c.Part.N)
}

func (c Card) part() int {
	if c.Part == nil {
		return 0
	}
	return c.Part.N
}

func (p Part) over() bool {
	return p.Left != nil
}

func partClosed(c Card) bool {
	return c.State == stateDone || c.Part.over()
}
